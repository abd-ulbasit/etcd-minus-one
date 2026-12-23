// Package follow keeps the copy of the data that a client has after a list and the watch events
// that followed. It is the PRD's tiny controller: a program that believes what the watch says.
//
// It exists so that a broken watch shows up as a wrong copy. The questions about Kubernetes compare
// the copy with what get and list show, and the replay compares it with the model.
//
// If it were wrong, a good run could look broken. Worse, if it repaired anything, by skipping a
// late event or asking again, a broken run could look fine. So it does not judge what it is told:
// a doubled or late event is applied like any other.
package follow

import (
	"fmt"
	"maps"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// Follower is one client's copy of the data.
type Follower struct {
	versions map[string]string // name to version
	at       string
}

// New starts from a list: the objects it showed and its version. In a recording these are the
// objects and the version of the OPEN line.
func New(objects record.Objects, version string) *Follower {
	versions := make(map[string]string, len(objects))
	for _, object := range objects {
		versions[object.Name] = object.Version
	}
	return &Follower{versions: versions, at: version}
}

// Apply does what one watch event says. A bookmark changes no object and only moves At.
//
// OPEN, CLOSED and ERROR lines are about the watch and are not changes of the data, so they are
// errors, like a type nobody knows. A caller has to decide what they mean: passing over them here
// would hide from it that the watch ended or started again. A refused line changes nothing.
func (f *Follower) Apply(line record.Watch) error {
	switch line.Type {
	case record.TypeAdded, record.TypeModified:
		f.versions[line.Name] = line.Version
	case record.TypeDeleted:
		delete(f.versions, line.Name)
	case record.TypeBookmark:
	default:
		return fmt.Errorf("applying a watch line of type %q, name %q, version %q: not a change or a bookmark",
			line.Type, line.Name, line.Version)
	}
	f.at = line.Version
	return nil
}

// Copy returns the objects, name to version. The map is the caller's to keep or change.
func (f *Follower) Copy() map[string]string {
	return maps.Clone(f.versions)
}

// At is the version of the last line applied, or of the list when there was none. It can go back,
// because a late event is applied too. Versions are compared only for equality.
func (f *Follower) At() string {
	return f.at
}
