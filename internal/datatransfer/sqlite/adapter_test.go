package sqlite

import (
	"bytes"
	"testing"
)

func TestLogicalRecordVerificationPreservesBytesAndTypes(t *testing.T) {
	for _, pair := range [][2][]any{
		{{"a\xff"}, {"a\xfe"}},
		{{nil}, {[]byte{}}},
		{{""}, {[]byte{}}},
		{{int64(1)}, {float64(1)}},
		{{"ab", "c"}, {"a", "bc"}},
	} {
		var first, second bytes.Buffer
		if err := hashRecord(&first, pair[0]); err != nil {
			t.Fatal(err)
		}
		if err := hashRecord(&second, pair[1]); err != nil {
			t.Fatal(err)
		}
		if bytes.Equal(first.Bytes(), second.Bytes()) {
			t.Fatal("distinct stored records have the same verification encoding")
		}
	}
}
