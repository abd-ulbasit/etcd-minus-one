package record

import (
	"encoding/json"
	"fmt"
)

// Answer is what one get, list or page of a list showed.
type Answer struct {
	Start int64  `json:"start"`
	End   int64  `json:"end"`
	Round int    `json:"round"`
	How   string `json:"how"`
	Page  int    `json:"page,omitempty"` // 1 or 2, for a page only
	Name  string `json:"name,omitempty"` // for a get only
	OK    bool   `json:"ok"`
	// Objects is what was shown.
	Objects Objects `json:"objects"`
	// Version is the version of the whole list, for a page with ok true. A failed request has none.
	Version string `json:"version,omitempty"`
	// Expired says that the page was refused because its history is gone. It is set for a page only.
	Expired *bool  `json:"expired,omitempty"`
	Error   string `json:"error"`
}

// Object is one object as an answer showed it.
type Object struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Marks are the marks of the writes the object shows, sorted. [] means none.
	Marks []string `json:"marks,omitzero"`
}

// Objects is written as [] when there are none.
type Objects []Object

func (o Objects) MarshalJSON() ([]byte, error) {
	if o == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]Object(o))
}

func (Answer) kind() string   { return "answer" }
func (Answer) inObservation() {}

func (a *Answer) UnmarshalJSON(data []byte) error {
	type plain Answer
	required := []string{"start", "end", "round", "how", "ok", "objects", "error"}
	found, err := strict(data, (*plain)(a), required, "name", "page", "version", "expired")
	if err != nil {
		return err
	}
	return refuseEmpty(found, "page", "version")
}

func (o *Object) UnmarshalJSON(data []byte) error {
	type plain Object
	_, err := strict(data, (*plain)(o), []string{"name", "version"}, "marks")
	return err
}

func (a Answer) check() error {
	if a.Round < 0 {
		return fmt.Errorf("round %d is below 0", a.Round)
	}
	if (a.How == HowGet) != (a.Name != "") {
		return fmt.Errorf("a get has a name and a list or page has none: how %q, name %q", a.How, a.Name)
	}
	return first(
		timeSet("start", a.Start), timeSet("end", a.End),
		oneOf("how", a.How, HowGet, HowList, HowPage),
		utf8Text("name", a.Name),
		a.checkPage(),
		utf8Text("version", a.Version),
		a.Objects.check())
}

// checkPage is about the three fields only a page has.
func (a Answer) checkPage() error {
	if a.How != HowPage {
		if a.Page != 0 || a.Expired != nil || a.Version != "" {
			return fmt.Errorf("only a page has page, expired and version: how %q", a.How)
		}
		return nil
	}
	switch {
	case a.Page != 1 && a.Page != 2:
		return fmt.Errorf("page %d is not 1 or 2", a.Page)
	case a.Expired == nil:
		return fmt.Errorf("a page needs expired")
	case *a.Expired && (a.OK || len(a.Objects) != 0):
		return fmt.Errorf("an expired page was refused: it has ok false and no objects")
	case a.OK != (a.Version != ""):
		return fmt.Errorf("a page has a version if it was answered, and only then: ok %v, version %q", a.OK, a.Version)
	}
	return nil
}

func (o Objects) check() error {
	for _, object := range o {
		if err := object.check(); err != nil {
			return fmt.Errorf("in an object: %w", err)
		}
	}
	return nil
}

func (o Object) check() error {
	if err := first(notEmpty("name", o.Name), notEmpty("version", o.Version)); err != nil {
		return err
	}
	return checkMarks("an object", o.Marks)
}

// checkMarks wants them sorted and each once, so that two answers with the same marks read the same.
func checkMarks(owner string, marks []string) error {
	if marks == nil {
		return fmt.Errorf("%s needs marks", owner)
	}
	for i, mark := range marks {
		if err := notEmpty("a mark in marks", mark); err != nil {
			return err
		}
		if i > 0 && mark <= marks[i-1] {
			return fmt.Errorf("marks %q are not sorted, or one is there twice", marks)
		}
	}
	return nil
}
