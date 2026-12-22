package database

import (
	"slices"
	"testing"
)

func TestMatchRestoreNames(t *testing.T) {
	stored := []string{"ＳｉＬ", "Sam", "SAM", "Mr.G", "CBT ;)", "Max/Icy", "Mega S", "りゅうか", "か\u3099く", "O'Neil", "A-B", "Dino\ue015", "\ue016\ue017", "Rex"}
	for _, c := range []struct {
		typed string
		want  []string
	}{
		{"ＳｉＬ", []string{"ＳｉＬ"}}, {"SiL", []string{"ＳｉＬ"}}, {"sil", []string{"ＳｉＬ"}},
		{"Sam", []string{"Sam"}}, {"SAM", []string{"SAM"}}, {"sam", []string{"Sam", "SAM"}}, // the exact name wins; else both (a mod reviews)
		{"Mr.G", []string{"Mr.G"}}, {"CBT ;)", []string{"CBT ;)"}}, {"Max/Icy", []string{"Max/Icy"}},
		{"MegaS", []string{"Mega S"}}, {"Mega\u3000S", []string{"Mega S"}},
		{"りゅうか", []string{"りゅうか"}}, {"がく", []string{"か\u3099く"}},
		{"O\u2019Neil", []string{"O'Neil"}}, {"A\u2013B", []string{"A-B"}}, {"AーB", []string{"A-B"}},
		{"Dino", []string{"Dino\ue015"}}, {"Dino\u2665", []string{"Dino\ue015"}},
		{"Re", []string{}}, {"Rexy", []string{}}, {"", []string{}}, {" ", []string{}}, {"\u2665", []string{}},
	} {
		if got := matchRestoreNames(c.typed, stored); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.typed, got, c.want)
		}
	}
}
