package tool

import (
	"strings"
	"testing"
)

func BenchmarkClean(b *testing.B) {
	h := NewHider("/Users/ana", "runner-key-1")
	for name, line := range map[string]string{"plain": "a line of ordinary text\n", "code": "fmt.Println(token, \"https://example.com/a\") // ok\n"} {
		text := strings.Repeat(line, 100<<10/len(line))
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				h.Clean(text)
			}
		})
	}
}
