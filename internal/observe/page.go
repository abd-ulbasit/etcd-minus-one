package observe

// Row 8: a list read in two pages. Page one is read once, and page two, with the token of page one,
// in every round from then on. "Expired" is an answer. Every other error ends the run.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// PageOne reads the first page of one object and keeps its token for the rounds. It must show
// ghost and leave keep for page two, or page two would show nothing that can be judged.
func (c *Client) PageOne(ctx context.Context) error {
	line, token, err := c.askPage(ctx, 0, 1, "")
	shows := slices.ContainsFunc(line.Objects, func(o record.Object) bool { return o.Name == Ghost })
	if err == nil && (!shows || token == "") {
		err = errors.New("it must show ghost and leave a page two")
	}
	c.token = token
	return errors.Join(wrap("page one", err), c.config.Observations.Add(line))
}

// pageTwo reads page two. A token whose history is gone is refused, and that is what Kubernetes
// showed, so it is written and the run goes on.
func (c *Client) pageTwo(ctx context.Context, round int) error {
	line, _, err := c.askPage(ctx, round, 2, c.token)
	var refusal *statusError
	if errors.As(err, &refusal) && refusal.Code == http.StatusGone && refusal.Reason == "Expired" {
		*line.Expired, err = true, nil
	}
	return errors.Join(wrap("page two", err), c.config.Observations.Add(line))
}

// askPage asks for a page of one object. It returns the line about it, not yet written, and the
// token for the next page.
func (c *Client) askPage(ctx context.Context, round, page int, token string) (record.Answer, string, error) {
	query := url.Values{"limit": {"1"}}
	if token != "" {
		query.Set("continue", token)
	}
	r, err := c.ask(ctx, http.MethodGet, configMaps+"?"+query.Encode(), nil)
	var list Listed
	var next string
	if err == nil {
		list, next, err = readPage(r.body)
	}
	if err == nil && page == 2 && next != "" {
		// The file has no place for a third page: page two would look like the whole rest.
		list, err = Listed{}, errors.New("it leaves a third page")
	}
	line := record.Answer{Start: r.start, End: r.end, Round: round, How: record.HowPage, Page: page,
		OK: err == nil, Objects: list.Objects, Version: list.Version, Expired: new(bool), Error: errorText(err)}
	return line, next, err
}

// readPage reads a part of a list, and the token for the rest, "" when there is none.
func readPage(body []byte) (Listed, string, error) {
	list, err := readObject(body, "ConfigMapList")
	if err != nil {
		return Listed{}, "", err
	}
	if list.Metadata.ResourceVersion == "" {
		return Listed{}, "", errors.New("the page has no version")
	}
	objects, err := readItems(list.Items)
	if err != nil {
		return Listed{}, "", fmt.Errorf("reading the page: %w", err)
	}
	return Listed{Version: list.Metadata.ResourceVersion, Objects: objects}, list.Metadata.Continue, nil
}
