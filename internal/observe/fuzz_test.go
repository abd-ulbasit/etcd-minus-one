package observe

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/abd-ulbasit/etcd-minus-one/internal/record"
)

// What the parser accepts, printed again, must be read the same.
func FuzzParseMetrics(f *testing.F) {
	f.Add([]byte(scrapeOne))
	f.Add([]byte(`a{x="\\",y="}"} 1`))
	f.Fuzz(func(t *testing.T, data []byte) {
		series, err := parseMetrics(data)
		if err != nil {
			return
		}
		var again strings.Builder
		for _, m := range series {
			again.WriteString(m.Name + "{" + m.Labels + "} " + m.Value + "\n")
		}
		got, err := parseMetrics([]byte(again.String()))
		if err != nil || !reflect.DeepEqual(got, series) {
			t.Fatalf("%q read as %+v, then as %+v, %v", data, series, got, err)
		}
	})
}

func FuzzParseEvent(f *testing.F) {
	with := func(name, data string) string {
		return strings.Replace(event("MODIFIED", name, "1"), `}}}`, `},"data":`+data+`}}`, 1)
	}
	for _, line := range []string{event("ADDED", "keep", "1"), event("BOOKMARK", "", "2"), gone, `{}`, `null`,
		with("keep", `{"w1":"","w2":""}`), with("keep", `{"w1":"","at":""}`), with("ghost", `{"w01":""}`)} {
		f.Add([]byte(line))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		line, err := parseEvent(data)
		if err != nil {
			return
		}
		// Whatever comes out is either refused by the writer or a line about a real event.
		switch line.Type {
		case record.TypeOpen, record.TypeClosed:
			t.Fatalf("%q became %s, which only the client may write", data, line.Type)
		}
		if line.Objects != nil {
			t.Fatalf("%q gave objects", data)
		}
		if checkEvent(data) != nil {
			return
		}
		// An accepted event of our objects holds nothing but marks.
		var sent struct{ Object object }
		if err := json.Unmarshal(data, &sent); err != nil {
			t.Fatalf("%q was accepted: %v", data, err)
		}
		if name := sent.Object.Metadata.Name; name != Keep && name != Ghost {
			return
		}
		for field := range sent.Object.Data {
			if len(field) < 2 || field[0] != 'w' || field[1] == '0' || strings.Trim(field[1:], "0123456789") != "" {
				t.Fatalf("%q was accepted with the field %q", data, field)
			}
		}
	})
}
