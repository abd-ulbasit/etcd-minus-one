package situation

import (
	"fmt"
	"slices"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// pair matches the writes of minus with the confirmed requests of the audit log, both ways. First
// by the version of an answer, then by object and time.
func (s *story) pair() error {
	// A request without a version names no write: every write has a revision.
	for _, r := range s.requests {
		s.name(r)
	}
	for _, check := range []func() error{s.checkShared, s.checkUnwritten, s.giveUnnamed, s.checkCounts} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// name gives r the write with the version of its answer that it holds. A create makes an object, so
// its version is not that of a delete.
func (s *story) name(r *request) {
	for _, c := range s.calls {
		if c.write() && c.object == r.object && c.revision() == r.version && r.holds(c) &&
			(c.op == record.CallPut || r.verb != verbCreate) {
			c.namers = append(c.namers, r)
			r.calls = append(r.calls, c)
			return
		}
	}
}

// shows says that during r minus passed a read of the key, or a write that etcd refused, which
// showed the object at this version. That is how a request that changed nothing looks.
func (s *story) shows(r *request, version string) bool {
	return slices.ContainsFunc(s.calls, func(c *call) bool {
		return c.object == r.object && c.answered && !c.write() && r.holds(c) &&
			fmt.Sprint(c.told.Newest) == version
	})
}

// checkShared is for a write that several answers name, as a delete may be asked twice. Only one of
// them wrote: every other one read.
func (s *story) checkShared() error {
	for _, c := range s.calls {
		if len(c.namers) < 2 {
			continue
		}
		var silent []*request
		for _, r := range c.namers {
			if !s.shows(r, c.revision()) {
				silent = append(silent, r)
			}
		}
		// A create has a write of its own, so beside one every other request has to have read.
		for _, r := range c.namers {
			if r.verb == verbCreate && slices.ContainsFunc(silent, func(o *request) bool { return o != r }) {
				return fmt.Errorf("rule: a create always has a write of its own: %s, revision %s, at %d is also "+
					"the answer of a request that did not read the key, so it may not be the write of %v",
					c.object, c.revision(), c.start, r)
			}
		}
		if len(silent) > 1 {
			return fmt.Errorf("rule: one write is of one request: %s, revision %s, at %d fits %v and %v, and "+
				"neither read the key", c.object, c.revision(), c.start, silent[0], silent[1])
		}
	}
	return nil
}

// checkUnwritten wants every confirmed request with a version and without a write of its own to
// have changed nothing. A create cannot: it makes what was not there.
func (s *story) checkUnwritten() error {
	for _, r := range s.requests {
		if !r.confirmed || r.version == "" || len(r.calls) > 0 {
			continue
		}
		// That the write was before the request ended needs no look at times: r has to have read it.
		written, elsewhere := false, object{}
		for _, c := range s.calls {
			if !c.write() || c.revision() != r.version {
				continue
			}
			if c.object == r.object {
				written = true
			} else {
				elsewhere = c.object
			}
		}
		switch {
		case !written && elsewhere != (object{}):
			return fmt.Errorf("rule: the version of an answer is that of a write of its object: %v is answered "+
				"with revision %s, which minus has for %s", r, r.version, elsewhere)
		case r.verb == verbCreate:
			return fmt.Errorf("rule: a create always has a write of its own: %v, revision %s, has none", r, r.version)
		case !written || !s.shows(r, r.version):
			return fmt.Errorf("rule: every confirmed request has a write, or changed nothing and read the key: "+
				"%v, revision %s", r, r.version)
		}
	}
	return nil
}

// takes says that r, by object and time, can be the request of a write that no version names.
func (r *request) takes(c *call) bool {
	if !r.confirmed || r.object != c.object || !r.holds(c) {
		return false
	}
	if r.version == "" {
		// A create makes an object: it deletes none.
		return c.op == record.CallPut || r.verb != verbCreate
	}
	// The put before the delete that the version names. checkCounts refuses a second write of any
	// other request too: asking here as well keeps its words about the write that fits no request.
	return r.removes() && c.op == record.CallPut && slices.ContainsFunc(r.calls, func(d *call) bool {
		return d.op == record.CallDelete && c.end <= d.start
	})
}

func (s *story) giveUnnamed() error {
	for _, c := range s.calls {
		if !c.write() || len(c.namers) > 0 {
			continue
		}
		var fits []*request
		for _, r := range s.requests {
			if r.takes(c) {
				fits = append(fits, r)
			}
		}
		switch len(fits) {
		case 0:
			return s.alone(c)
		case 1:
			c.namers = fits
			fits[0].calls = append(fits[0].calls, c)
		default:
			return fmt.Errorf("rule: a write that no version names fits one request: the %s of %s, revision %s, "+
				"at %d fits %v and %v", c.op, c.object, c.revision(), c.start, fits[0], fits[1])
		}
	}
	return nil
}

// alone says why a write has no request.
func (s *story) alone(c *call) error {
	for _, r := range s.requests {
		// A request that ran out of time may end before etcd answers.
		if !r.confirmed && r.object.resource == c.object.resource && (r.object.name == c.object.name ||
			r.object.name == "") && r.start <= c.start && c.start <= r.end {
			return fmt.Errorf("rule: every write has a confirmed request: the %s of %s, revision %s, at %d fits "+
				"only a request which ended with an error, %v: nobody was told of this write, and we do not know "+
				"yet how often this happens", c.op, c.object, c.revision(), c.start, r)
		}
	}
	return fmt.Errorf("rule: every write has a confirmed request: no request in the audit log fits the %s of "+
		"%s, revision %s, at %d", c.op, c.object, c.revision(), c.start)
}

// checkCounts wants one write for each request, or for a removal a put and then a delete.
func (s *story) checkCounts() error {
	for _, r := range s.requests {
		if !r.confirmed {
			continue
		}
		slices.SortFunc(r.calls, func(a, b *call) int { return int(a.start - b.start) })
		switch {
		case len(r.calls) == 0 && r.version == "":
			return fmt.Errorf("rule: every confirmed request has a write: %v has none, and its answer has no "+
				"version by which to show that it changed nothing", r)
		case len(r.calls) < 2:
		case len(r.calls) > 2 || !r.removes() || r.calls[0].op != record.CallPut ||
			r.calls[1].op != record.CallDelete || r.calls[0].end > r.calls[1].start:
			return fmt.Errorf("rule: one request is one write, or the put and the delete of a Pod: %v holds "+
				"revisions %s and %s", r, r.calls[0].revision(), r.calls[1].revision())
		}
	}
	return nil
}
