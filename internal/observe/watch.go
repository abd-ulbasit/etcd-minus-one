package observe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Watch opens watch number 1, 2 or 3 from a list, with bookmarks on, and records OPEN, every event and,
// when it ends for any reason, CLOSED. Cancel ctx to stop it.
//
// The channel gets one value once CLOSED is written. It is an error only when an event could not be
// recorded: the Writer then refuses its end line. How the watch ended is for the judge.
func (c *Client) Watch(ctx context.Context, number int, from Listed) (<-chan error, error) {
	if from.Version == "" {
		// The server would take that as "from now" and the list would not be where the watch began.
		return nil, errors.New("watch: the list to start from has no version")
	}
	query := url.Values{"watch": {"true"}, "allowWatchBookmarks": {"true"}, "resourceVersion": {from.Version}}
	response, err := c.send(ctx, http.MethodGet, configMaps+"?"+query.Encode(), nil)
	if err != nil {
		line := record.Watch{T: c.config.Clock.Now(), Watch: number, Type: record.TypeError}
		return nil, errors.Join(fmt.Errorf("watch from version %s: %w", from.Version, err), c.config.Observations.Add(line))
	}
	objects := from.Objects
	if objects == nil {
		objects = record.Objects{}
	}
	open := record.Watch{T: c.config.Clock.Now(), Watch: number, Type: record.TypeOpen, Version: from.Version, Objects: objects}
	if err := c.config.Observations.Add(open); err != nil {
		response.Body.Close()
		return nil, err
	}
	done := make(chan error, 1)
	go func() {
		defer response.Body.Close()
		done <- c.follow(number, response.Body)
	}()
	return done, nil
}

// follow records the events until the answer ends.
func (c *Client) follow(number int, body io.Reader) error {
	events := json.NewDecoder(body)
	for {
		var raw json.RawMessage
		if err := events.Decode(&raw); err != nil {
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				return c.spoil(number, err)
			}
			// The answer ended, or the connection did, possibly in the middle of an event.
			return c.config.Observations.Add(record.Watch{T: c.config.Clock.Now(), Watch: number, Type: record.TypeClosed})
		}
		line, err := parseEvent(raw)
		if err == nil {
			err = checkEvent(raw)
		}
		if err != nil {
			return c.spoil(number, err)
		}
		line.T, line.Watch = c.config.Clock.Now(), number
		if err := c.config.Observations.Add(line); err != nil {
			return err
		}
		c.told.note(line)
	}
}

// spoil is for an event we cannot record. Skipping it would leave a hole that looks like a change
// Kubernetes never sent. So we hand the Writer a line it refuses: it then never writes its end line.
func (c *Client) spoil(number int, cause error) error {
	refused := c.config.Observations.Add(record.Watch{T: c.config.Clock.Now(), Watch: number, Type: "UNREADABLE"})
	return errors.Join(fmt.Errorf("reading an event of watch %d: %w", number, cause), refused)
}

// parseEvent reads one event as the API server sends it. The result has no time or watch number.
func parseEvent(raw []byte) (record.Watch, error) {
	var event struct {
		Type   string `json:"type"`
		Object object `json:"object"`
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return record.Watch{}, err
	}
	switch event.Type {
	case record.TypeError:
		return record.Watch{Type: event.Type}, nil
	case record.TypeAdded, record.TypeModified, record.TypeDeleted, record.TypeBookmark:
		name, version := event.Object.Metadata.Name, event.Object.Metadata.ResourceVersion
		return record.Watch{Type: event.Type, Name: name, Version: version}, nil
	}
	return record.Watch{}, fmt.Errorf("an event of type %q", event.Type)
}
