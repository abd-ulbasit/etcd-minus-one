package record

import "testing"

// The search has to go on after an escape that is fine, to find a half pair behind it.
func TestLoneSurrogate(t *testing.T) {
	for data, want := range map[string]bool{
		`\ud800`:              true, // nothing before or after it
		`a\n\ud800`:           true, // behind another escape
		`\u0041\ud800`:        true, // behind a \u escape that is no surrogate
		`\\ud800`:             false,
		`\ud83d\ude00\n`:      false,
		`\ud83d\ude00\udc00x`: true,
	} {
		if got := loneSurrogate([]byte(data)); got != want {
			t.Errorf("%s: got %v", data, got)
		}
	}
}

func TestEscapedRune(t *testing.T) {
	if r, ok := escapedRune([]byte(`\u0041`)); !ok || r != 'A' {
		t.Errorf("exactly one escape: %q, %v", r, ok)
	}
	for _, data := range []string{`\u`, `\u004`, `\n0041`, `xu0041`, `\u00zz`} {
		if _, ok := escapedRune([]byte(data)); ok {
			t.Errorf("%s was read as a \\u escape", data)
		}
	}
}
