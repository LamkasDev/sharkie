package main

import (
	"go/format"
	"log"
	"os"
	"regexp"
	"strings"
)

// Post-processing step for hsp which adds uintptr support without weird workarounds.
func main() {
	for _, filePath := range os.Args[1:] {
		if !strings.Contains(filePath, "_gen.go") {
			continue
		}
		content, err := os.ReadFile(filePath)
		if err != nil {
			log.Fatal(err)
		}

		// Fix MarshalHash calls.
		reHash := regexp.MustCompile(`(?s)if oTemp, err := z\.([a-zA-Z0-9]+)\.MarshalHash\(\); err != nil \{\s+return nil, err\s+\} else \{\s+o = hsp\.AppendBytes\(o, oTemp\)\s+\}`)
		content = reHash.ReplaceAllFunc(content, func(match []byte) []byte {
			submatch := reHash.FindSubmatch(match)
			if strings.HasSuffix(string(submatch[1]), "Context") {
				return match
			}
			return []byte("o = hsp.AppendUint64(o, uint64(z." + string(submatch[1]) + "))")
		})

		// Fix Msgsize calculations.
		reSize := regexp.MustCompile(`\+ \d+ \+ z\.([a-zA-Z0-9]+)\.Msgsize\(\)`)
		content = reSize.ReplaceAllFunc(content, func(match []byte) []byte {
			submatch := reSize.FindSubmatch(match)
			if strings.HasSuffix(string(submatch[1]), "Context") {
				return match
			}
			return []byte("+ hsp.Uint64Size")
		})

		// Keep the allocating API, and also allow callers to supply scratch space.
		reMarshal := regexp.MustCompile(`func \(z ([^\n]+)\) MarshalHash\(\) \(o \[\]byte, err error\) \{\s+var b \[\]byte`)
		content = reMarshal.ReplaceAll(content, []byte("func (z $1) MarshalHash() (o []byte, err error) {\nreturn z.AppendHash(nil)\n}\n\n// AppendHash appends the hash encoding to caller-owned storage.\nfunc (z $1) AppendHash(b []byte) (o []byte, err error) {"))

		// Nested encodings keep their existing MessagePack byte-string framing.
		// Small values fit on the stack; Require grows the buffer for larger ones.
		reNested := regexp.MustCompile(`if oTemp, err := (z\.[a-zA-Z0-9]+(?:\[[a-zA-Z0-9]+\])?)\.MarshalHash\(\); err != nil \{\s+return nil, err\s+\} else \{\s+o = hsp\.AppendBytes\(o, oTemp\)\s+\}`)
		content = reNested.ReplaceAll(content, []byte("{\nvar scratch [512]byte\nif oTemp, err := $1.AppendHash(scratch[:0]); err != nil {\nreturn nil, err\n} else {\no = hsp.AppendBytes(o, oTemp)\n}\n}"))

		content, err = format.Source(content)
		if err != nil {
			log.Fatal(err)
		}

		if err = os.WriteFile(filePath, []byte(content), 0644); err != nil {
			panic(err)
		}

		err = os.Remove(strings.Replace(filePath, "_gen.go", "_gen_test.go", 1))
		if err != nil && !os.IsNotExist(err) {
			panic(err)
		}
	}
}
