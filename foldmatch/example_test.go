package foldmatch_test

import (
	"fmt"

	"github.com/phamviet86/public-foldgrep/foldmatch"
)

func Example() {
	m, err := foldmatch.Compile("caf\u00e9", foldmatch.Options{Level: foldmatch.NoAccent})
	if err != nil {
		panic(err)
	}
	text := "caf\u00e9, cafe\u0301, cafe"
	for _, x := range m.FindAll([]byte(text)) {
		fmt.Printf("%d-%d %+q %s\n", x.Start, x.End, text[x.Start:x.End], x.Level)
	}
	// Output:
	// 0-5 "caf\u00e9" exact
	// 7-13 "cafe\u0301" equivalent
	// 15-19 "cafe" no-accent
}
