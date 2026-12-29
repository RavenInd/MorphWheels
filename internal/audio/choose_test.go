package audio

import "testing"

func TestChooseOutput(t *testing.T) {
	ids := []string{"local", "cable", ""}
	for _, c := range []struct {
		s, id string
		bad   bool
	}{
		{"0", "", false}, {"1", "local", false}, {" 2\r\n", "cable", false},
		{"-1", "", true}, {"3", "", true}, {"4", "", true}, {"", "", true}, {"1 2", "", true},
	} {
		v, e := chooseOutput(c.s, ids)
		if v != c.id || (e != nil) != c.bad {
			t.Fatal(c, v, e)
		}
	}
}
