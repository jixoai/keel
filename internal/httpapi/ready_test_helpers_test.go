package httpapi

import (
	"io"
	"log/slog"
)

// testBufferedLogger is a slog logger that writes every record into w (the
// handler's log detail assertions read it back).
func testBufferedLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, nil))
}
