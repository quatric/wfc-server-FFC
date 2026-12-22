package logging

import (
	"bytes"
	"strings"
	"testing"
)

func TestCappedWriter(t *testing.T) {
	var b bytes.Buffer
	c := &cappedWriter{w: &b, left: 10}
	for i := 0; i < 5; i++ {
		if n, err := c.Write([]byte("abcd")); n != 4 || err != nil {
			t.Fatal(n, err)
		}
	}
	if s := b.String(); !strings.HasPrefix(s, "abcdabcd") || strings.Count(s, "abcd") != 2 || strings.Count(s, "full") != 1 {
		t.Fatalf("%q", s)
	}
}
