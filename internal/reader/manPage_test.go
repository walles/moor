package reader

import (
	"strings"
	"testing"

	log "github.com/sirupsen/logrus"
	"gotest.tools/v3/assert"
)

// Until IsManPage() has a final answer, it runs on the UI goroutine for every
// rendered line, so it must not scan whole lines. Performance sensitive.
//
// To run:
//
//	go test -bench=BenchmarkDetectManPage -benchmem ./internal/reader/
//
// Ref: https://github.com/walles/moor/issues/358
func BenchmarkDetectManPage(b *testing.B) {
	log.SetLevel(log.WarnLevel)

	const megabytes = 5
	builder := strings.Builder{}
	for builder.Len() < megabytes*1024*1024 {
		builder.WriteString("Romani ite domum. ")
	}
	b.SetBytes(int64(builder.Len()))

	reader := NewFromTextForTesting(b.Name(), builder.String())
	assert.NilError(b, reader.Wait())

	for b.Loop() {
		// Measure the scan, not the cached answer
		reader.isManPage.Store(nil)

		reader.IsManPage()
	}
}
