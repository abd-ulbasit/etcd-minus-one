package record

import "fmt"

// lineChecker checks the body lines of one file, for the reader and the writer alike. It has to
// remember one thing: a message does not name its method, the open line of its stream does.
type lineChecker struct {
	methods map[int]string // the method of each stream that was opened
}

func newLineChecker() *lineChecker {
	return &lineChecker{methods: map[int]string{}}
}

func (c *lineChecker) check(line Line) error {
	if err := line.check(); err != nil {
		return err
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
