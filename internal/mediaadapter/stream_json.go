package mediaadapter

// Streaming JSON request bodies.
//
// Media requests may carry a layerfs image reference. The image must never be
// read into a []byte or base64-encoded into a string: a 32MiB image would then
// coexist with a ~43MiB base64 copy and the json.Marshal buffer. The writers
// below serialize request objects by hand: scalar fields use a small bounded
// write, and a BlobReference is opened and piped through base64.NewEncoder
// directly into the HTTP request body. See references.go for the matching
// resolver contract.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jixoai/keel/internal/layerfs"
)

// streamJSONBody starts a goroutine that writes one JSON body into a pipe and
// returns the read side for the HTTP transport. An error from write is surfaced
// to the transport through CloseWithError. The caller owns the reader and
// should close it once the request finishes.
func streamJSONBody(write func(io.Writer) error) *io.PipeReader {
	reader, writer := io.Pipe()
	go func() {
		if err := write(writer); err != nil {
			_ = writer.CloseWithError(err)
			return
		}
		_ = writer.Close()
	}()
	return reader
}

// jsonObjectWriter is a small streaming JSON object writer. It exists so a
// media request can interleave a streamed image with ordinary scalar fields
// without materializing the whole request.
type jsonObjectWriter struct {
	w      io.Writer
	first  bool
	closed bool
}

func newJSONObject(w io.Writer) *jsonObjectWriter {
	_, _ = io.WriteString(w, "{")
	return &jsonObjectWriter{w: w, first: true}
}

func (o *jsonObjectWriter) key(name string) error {
	if !o.first {
		if _, err := io.WriteString(o.w, ","); err != nil {
			return err
		}
	}
	o.first = false
	if err := writeJSONString(o.w, name); err != nil {
		return err
	}
	_, err := io.WriteString(o.w, ":")
	return err
}

func (o *jsonObjectWriter) stringField(name, value string) error {
	if err := o.key(name); err != nil {
		return err
	}
	return writeJSONString(o.w, value)
}

func (o *jsonObjectWriter) intField(name string, value int) error {
	if err := o.key(name); err != nil {
		return err
	}
	_, err := io.WriteString(o.w, strconv.Itoa(value))
	return err
}

func (o *jsonObjectWriter) boolField(name string, value bool) error {
	if err := o.key(name); err != nil {
		return err
	}
	if value {
		_, err := io.WriteString(o.w, "true")
		return err
	}
	_, err := io.WriteString(o.w, "false")
	return err
}

func (o *jsonObjectWriter) rawField(name string, write func(io.Writer) error) error {
	if err := o.key(name); err != nil {
		return err
	}
	return write(o.w)
}

func (o *jsonObjectWriter) close() error {
	if o.closed {
		return nil
	}
	o.closed = true
	_, err := io.WriteString(o.w, "}")
	return err
}

// writeJSONString writes s as a JSON string without building a second copy.
// Long safe ASCII runs (for example a data URL) are written in bounded chunks,
// not one byte at a time; the original string is never duplicated wholesale.
func writeJSONString(w io.Writer, s string) error {
	if _, err := io.WriteString(w, `"`); err != nil {
		return err
	}
	for index := 0; index < len(s); {
		start := index
		for index < len(s) {
			c := s[index]
			if c < 0x20 || c == '"' || c == '\\' || c >= utf8.RuneSelf {
				break
			}
			index++
		}
		if index > start {
			if err := writeStringChunks(w, s[start:index]); err != nil {
				return err
			}
		}
		if index >= len(s) {
			break
		}
		c := s[index]
		switch {
		case c == '"' || c == '\\':
			if _, err := io.WriteString(w, "\\"); err != nil {
				return err
			}
			if _, err := w.Write([]byte{c}); err != nil {
				return err
			}
			index++
		case c == '\n':
			if _, err := io.WriteString(w, `\n`); err != nil {
				return err
			}
			index++
		case c == '\r':
			if _, err := io.WriteString(w, `\r`); err != nil {
				return err
			}
			index++
		case c == '\t':
			if _, err := io.WriteString(w, `\t`); err != nil {
				return err
			}
			index++
		case c < 0x20:
			if _, err := fmt.Fprintf(w, `\u%04x`, c); err != nil {
				return err
			}
			index++
		default:
			r, size := utf8.DecodeRuneInString(s[index:])
			if r == utf8.RuneError && size == 1 {
				if _, err := io.WriteString(w, `\ufffd`); err != nil {
					return err
				}
				index++
				continue
			}
			if _, err := w.Write([]byte(s[index : index+size])); err != nil {
				return err
			}
			index += size
		}
	}
	_, err := io.WriteString(w, `"`)
	return err
}

// writeStringChunks writes a string in bounded pieces. The chunk slice is
// converted by io.WriteString at 32KiB, so a large data URL is not copied as
// one additional string.
func writeStringChunks(w io.Writer, value string) error {
	const chunk = 32 << 10
	for len(value) > 0 {
		size := len(value)
		if size > chunk {
			size = chunk
		}
		if _, err := io.WriteString(w, value[:size]); err != nil {
			return err
		}
		value = value[size:]
	}
	return nil
}

// writeMediaInputJSON writes one resolved input as a JSON value: a quoted URL,
// or a quoted data URL whose payload is streamed from layerfs or a bounded
// stream. It never builds the data URL string in memory.
func writeMediaInputJSON(w io.Writer, input MediaInput, store *layerfs.Store) error {
	if input.Stream != nil {
		return writeStreamInputJSON(w, input.Stream)
	}
	if input.Blob == nil {
		return writeJSONString(w, input.URL)
	}
	if sizer, ok := w.(blobJSONSizer); ok {
		// Measuring pass (request body estimate): account the exact
		// base64-expanded length instead of opening layerfs. The prefix and
		// closing quote go through the same writer, so the count matches the
		// streamed body byte for byte. Validation stays on the real send path.
		if _, err := io.WriteString(w, `"data:`+input.Blob.Mime+`;base64,`); err != nil {
			return err
		}
		sizer.addEncodedBlob(input.Blob.Size)
		_, err := io.WriteString(w, `"`)
		return err
	}
	if store == nil {
		return configError("media", "stream", "a layerfs image reference needs an artifact store")
	}
	if !input.Blob.Hash.Valid() || input.Blob.Size <= 0 || supportedImageMIME(input.Blob.Mime) == "" {
		return configError("media", "stream", "the layerfs image reference is malformed")
	}
	object, err := store.Open(input.Blob.Hash)
	if err != nil {
		return &Error{
			Family: "media", Op: "stream", Kind: KindRequest,
			Message: fmt.Sprintf("layerfs object %s is not available", input.Blob.Hash.Prefixed()),
			Err:     err,
		}
	}
	defer func() { _ = object.Close() }()
	if _, err := io.WriteString(w, `"data:`+input.Blob.Mime+`;base64,`); err != nil {
		return err
	}
	encoder := base64.NewEncoder(base64.StdEncoding, w)
	copied, copyErr := io.Copy(encoder, io.LimitReader(object, input.Blob.Size))
	closeErr := encoder.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if copied != input.Blob.Size {
		return &Error{
			Family: "media", Op: "stream", Kind: KindRequest,
			Message: fmt.Sprintf("layerfs object %s changed while it was streamed", input.Blob.Hash.Prefixed()),
		}
	}
	_, err = io.WriteString(w, `"`)
	return err
}

// streamReadError preserves a Desk coded read failure (the chunked-frame
// ceiling) while leaving ordinary transport/read errors for providerError.
func streamReadError(err error) error {
	var coded interface{ DeskCode() string }
	if errors.As(err, &coded) && coded.DeskCode() == "frame_too_large" {
		return &Error{
			Family: "media", Op: "stream", Kind: KindRequest,
			Message: "Desk frame exceeds the 8 MiB contract limit", Err: err,
		}
	}
	return err
}

// writeStreamInputJSON copies a bounded stream (a Desk frame) through a
// base64 encoder directly into the request body. The stream is opened exactly
// once on the send path; the body-size measurement pass only accounts the
// declared size.
func writeStreamInputJSON(w io.Writer, stream *StreamReference) error {
	if stream == nil || !stream.Valid() {
		return configError("media", "stream", "the image stream reference is malformed or over the size limit")
	}
	if sizer, ok := w.(blobJSONSizer); ok {
		if _, err := io.WriteString(w, `"data:`+stream.Mime+`;base64,`); err != nil {
			return err
		}
		sizer.addEncodedBlob(stream.Size)
		_, err := io.WriteString(w, `"`)
		return err
	}
	body, err := stream.Open()
	if err != nil {
		var typed *Error
		if errors.As(err, &typed) {
			return typed
		}
		return &Error{
			Family: "media", Op: "stream", Kind: KindProviderUnavailable,
			Message: "the image stream could not be opened: " + sanitize(err.Error(), ""),
			Err:     err,
		}
	}
	if body == nil {
		return configError("media", "stream", "the image stream opener returned no body")
	}
	defer func() { _ = body.Close() }()
	if _, err := io.WriteString(w, `"data:`+stream.Mime+`;base64,`); err != nil {
		return err
	}
	encoder := base64.NewEncoder(base64.StdEncoding, w)
	copied, copyErr := io.Copy(encoder, io.LimitReader(body, stream.Size+1))
	closeErr := encoder.Close()
	if copyErr != nil {
		return streamReadError(copyErr)
	}
	if closeErr != nil {
		return streamReadError(closeErr)
	}
	if copied != stream.Size {
		return &Error{
			Family: "media", Op: "stream", Kind: KindRequest,
			Message: fmt.Sprintf("image stream changed while it was sent: got %d bytes, want %d", copied, stream.Size),
		}
	}
	_, err = io.WriteString(w, `"`)
	return err
}

// effectiveMediaInput prefers the structured resolver output and falls back to
// the legacy string a direct caller may supply.
func effectiveMediaInput(structured MediaInput, legacy string) MediaInput {
	if !structured.IsZero() {
		return structured
	}
	legacy = strings.TrimSpace(legacy)
	if legacy == "" {
		return MediaInput{}
	}
	return MediaInput{URL: legacy}
}

func effectiveMediaInputs(structured []MediaInput, legacy []string) []MediaInput {
	if len(structured) > 0 {
		out := make([]MediaInput, 0, len(structured))
		for _, input := range structured {
			if !input.IsZero() {
				out = append(out, input)
			}
		}
		return out
	}
	if len(legacy) == 0 {
		return nil
	}
	out := make([]MediaInput, 0, len(legacy))
	for _, value := range legacy {
		value = strings.TrimSpace(value)
		if value != "" {
			out = append(out, MediaInput{URL: value})
		}
	}
	return out
}

// writeOptionalString writes a field only when value is non-empty.
func (o *jsonObjectWriter) optionalString(name, value string) error {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return o.stringField(name, value)
}

// writeOptionalInt writes a field only when value is non-zero.
func (o *jsonObjectWriter) optionalInt(name string, value int) error {
	if value == 0 {
		return nil
	}
	return o.intField(name, value)
}

// writeOptionalBool writes a field only when value is non-nil.
func (o *jsonObjectWriter) optionalBool(name string, value *bool) error {
	if value == nil {
		return nil
	}
	return o.boolField(name, *value)
}

// writeOptionalIntPtr writes a field only when value is non-nil.
func (o *jsonObjectWriter) optionalIntPtr(name string, value *int) error {
	if value == nil {
		return nil
	}
	return o.intField(name, *value)
}

// writeMediaInputsArray writes a JSON array of resolved inputs.
func writeMediaInputsArray(w io.Writer, inputs []MediaInput, store *layerfs.Store) error {
	if _, err := io.WriteString(w, "["); err != nil {
		return err
	}
	for index, input := range inputs {
		if index > 0 {
			if _, err := io.WriteString(w, ","); err != nil {
				return err
			}
		}
		if err := writeMediaInputJSON(w, input, store); err != nil {
			return err
		}
	}
	_, err := io.WriteString(w, "]")
	return err
}

// blobJSONSizer is implemented by a measuring writer. writeMediaInputJSON
// accounts an encoded blob through it by its exact base64-expanded length
// instead of opening layerfs, so the estimate never reads image bytes.
type blobJSONSizer interface {
	addEncodedBlob(size int64)
}

// bodySizeWriter counts the exact bytes a request writer emits without keeping
// them. The same writer functions that stream the real request produce the
// estimate, so framing, JSON escaping and base64 expansion stay one source of
// truth.
type bodySizeWriter struct {
	bytes int64
}

func (w *bodySizeWriter) Write(p []byte) (int, error) {
	w.bytes += int64(len(p))
	return len(p), nil
}

func (w *bodySizeWriter) addEncodedBlob(size int64) {
	// base64.StdEncoding pads every three input bytes to four characters.
	w.bytes += (size + 2) / 3 * 4
}

// measureJSONBody returns the serialized body size the same writer will send.
// It is computed before the request starts; a blob contributes its encoded
// length and is never opened here.
func measureJSONBody(write func(io.Writer) error) (int64, error) {
	sizer := &bodySizeWriter{}
	if err := write(sizer); err != nil {
		return 0, err
	}
	return sizer.bytes, nil
}
