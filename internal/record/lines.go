package record

import "fmt"

// lineChecker checks the body lines of one file, for the reader and the writer alike. Format 2 needs
// it to remember one thing: a message does not name its method, the open line of its stream does.
type lineChecker struct {
	v2      bool
	methods map[int]string // the method of each stream that was opened
}

func newLineChecker(run Run) *lineChecker {
	return &lineChecker{v2: run.Format == Format2, methods: map[int]string{}}
}

func (c *lineChecker) check(line Line) error {
	if err := line.check(c.v2); err != nil {
		return err
	}
	if !c.v2 {
		return nil // line.check has refused every new field
	}
	switch l := line.(type) {
	case Open:
		c.methods[l.Stream] = l.Method
	case Message:
		method, ok := c.methods[l.Stream]
		if !ok {
			return fmt.Errorf("no open line before this message of stream %d", l.Stream)
		}
		return l.checkCalls(method)
	}
	return nil
}
