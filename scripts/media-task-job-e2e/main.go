// Command media-task-job-e2e is the real-provider harness for the
// asynchronous task-job media wire (jixoai/keel#133 follow-up). It builds the
// production TaskJobImageProvider/TaskJobVideoProvider, runs exactly one
// generation, downloads the result through the production SSRF-safe fetcher,
// persists it into a real layerfs store and prints the objective facts (task
// id, sha256, byte size, dimensions/duration, usage).
//
// It never prints or writes a credential: the key is read from the environment
// and only the Authorization header path inside mediaadapter sees it. A
// timeout/failure is reported as-is; nothing retries a submit.
//
// Usage:
//
//	KEEL_E2E_BASE_URL=... KEEL_E2E_API_KEY=... KEEL_E2E_EVIDENCE=/tmp/x \
//	  go run . --image
//	... --video
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jixoai/keel/internal/layerfs"
	"github.com/jixoai/keel/internal/mediaadapter"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
}

func run() error {
	mode := ""
	for _, arg := range os.Args[1:] {
		switch arg {
		case "--image", "--video":
			mode = strings.TrimPrefix(arg, "--")
		default:
			return fmt.Errorf("unknown argument %q", arg)
		}
	}
	if mode == "" {
		return errors.New("usage: e2e --image | --video")
	}
	baseURL := strings.TrimSpace(os.Getenv("KEEL_E2E_BASE_URL"))
	apiKey := strings.TrimSpace(os.Getenv("KEEL_E2E_API_KEY"))
	evidence := strings.TrimSpace(os.Getenv("KEEL_E2E_EVIDENCE"))
	if baseURL == "" || apiKey == "" {
		return errors.New("KEEL_E2E_BASE_URL and KEEL_E2E_API_KEY are required")
	}
	model := strings.TrimSpace(os.Getenv("KEEL_E2E_IMAGE_MODEL"))
	if mode == "video" {
		model = strings.TrimSpace(os.Getenv("KEEL_E2E_VIDEO_MODEL"))
	}
	if model == "" {
		return errors.New("the model id for this mode is required")
	}

	storeRoot := filepath.Join(evidence, "artifacts-"+mode)
	store, err := layerfs.Open(storeRoot, layerfs.Options{})
	if err != nil {
		return fmt.Errorf("open layerfs: %w", err)
	}
	defer func() { _ = store.Close() }()

	// The real base serves result URLs on a public CDN; a local smoke run of
	// this harness may serve them on loopback, which the production fetcher
	// refuses. The opt-out exists only for that local smoke path.
	fetcher := mediaadapter.AssetFetcher(mediaadapter.NewHTTPFetcher(mediaadapter.DefaultAssetBytes))
	if strings.TrimSpace(os.Getenv("KEEL_E2E_ALLOW_PRIVATE_HOSTS")) == "1" {
		fetcher = mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{
			MaxBytes: mediaadapter.DefaultAssetBytes, AllowPrivateHosts: true,
		})
	}
	capture := &taskCapture{base: http.DefaultTransport}
	client := &http.Client{Transport: capture, Timeout: 2 * time.Minute}

	started := time.Now()
	facts := runFacts{
		Mode:      mode,
		Model:     model,
		StartedAt: started.UTC().Format(time.RFC3339),
	}

	switch mode {
	case "image":
		facts, err = runImage(baseURL, apiKey, model, store, fetcher, client, capture, facts)
	case "video":
		facts, err = runVideo(baseURL, apiKey, model, store, fetcher, client, capture, facts)
	}
	facts.WallMs = time.Since(started).Milliseconds()
	facts.TaskID = capture.taskID()
	if err != nil {
		facts.Error = err.Error()
	}

	raw, marshalErr := json.MarshalIndent(facts, "", "  ")
	if marshalErr != nil {
		return marshalErr
	}
	output := os.Getenv("KEEL_E2E_RESULT")
	if output == "" {
		output = filepath.Join(evidence, mode+".json")
	}
	if err := os.WriteFile(output, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("write result: %w", err)
	}
	return err
}

// runFacts is the evidence document. It carries no credential.
type runFacts struct {
	Mode       string `json:"mode"`
	Model      string `json:"model"`
	StartedAt  string `json:"startedAt"`
	TaskID     string `json:"taskId,omitempty"`
	Usage      any    `json:"usage,omitempty"`
	BlobID     string `json:"blobId,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	Mime       string `json:"mime,omitempty"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	FrameCount int    `json:"frameCount,omitempty"`
	VideoMs    int64  `json:"videoMs,omitempty"`
	ProbeError string `json:"probeError,omitempty"`
	WallMs     int64  `json:"wallMs,omitempty"`
	Error      string `json:"error,omitempty"`
}

// taskCapture is a recording RoundTripper: it buffers the submit response
// (bounded) and extracts the provider's task_id so the evidence can name the
// exact task. It never logs a header.
type taskCapture struct {
	base http.RoundTripper

	mu     sync.Mutex
	value  string
	status int
	body   []byte
}

func (c *taskCapture) taskID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.value
}

func (c *taskCapture) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return resp, err
	}
	submit := req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/generations")
	if !submit {
		return resp, nil
	}
	const limit = 64 << 10
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, limit))
	_ = resp.Body.Close()
	if readErr != nil {
		return nil, readErr
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	c.mu.Lock()
	c.status = resp.StatusCode
	c.body = body
	c.value = extractTaskID(body)
	c.mu.Unlock()
	return resp, nil
}

func extractTaskID(body []byte) string {
	var envelope struct {
		TaskID string `json:"task_id"`
		Data   struct {
			TaskID string `json:"task_id"`
		} `json:"data"`
		Entries []struct {
			TaskID string `json:"task_id"`
		} `json:"-"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if envelope.TaskID != "" {
			return envelope.TaskID
		}
		if envelope.Data.TaskID != "" {
			return envelope.Data.TaskID
		}
	}
	var images struct {
		Data []struct {
			TaskID string `json:"task_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &images); err == nil {
		for _, entry := range images.Data {
			if entry.TaskID != "" {
				return entry.TaskID
			}
		}
	}
	return ""
}

func runImage(baseURL, apiKey, model string, store *layerfs.Store, fetcher mediaadapter.AssetFetcher, client *http.Client, capture *taskCapture, facts runFacts) (runFacts, error) {
	provider, err := mediaadapter.NewTaskJobImageProvider(mediaadapter.TaskJobImageConfig{
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Model:        model,
		Store:        store,
		Client:       client,
		PollInterval: 5 * time.Second,
		JobTimeout:   15 * time.Minute,
	})
	if err != nil {
		return facts, err
	}
	adapter := &mediaadapter.ImageAdapter{
		Provider: provider,
		Store:    &mediaadapter.LayerFSStore{Store: store},
		Fetcher:  fetcher,
	}
	request := mediaadapter.ImageRequest{
		Prompt:      strings.TrimSpace(os.Getenv("KEEL_E2E_IMAGE_PROMPT")),
		AspectRatio: "square",
		N:           1,
	}
	// The task-job wire journals the billable submit by durable tool-call
	// identity; use the same single identity the real runner would pass.
	ctx := mediaadapter.WithToolCallID(mediaadapter.WithArtifactSession(context.Background(), "e2e-session-image"), "e2e-call-image-1")
	result, err := adapter.Generate(ctx, "e2e-session-image", request)
	if err != nil {
		return facts, err
	}
	if len(result.Images) != 1 {
		return facts, fmt.Errorf("provider returned %d images, want 1", len(result.Images))
	}
	artifact := result.Images[0]
	facts.BlobID = artifact.BlobID
	facts.Bytes = artifact.Size
	facts.Mime = artifact.Mime
	facts.Usage = result.Usage
	facts.Width, facts.Height = artifact.Width, artifact.Height
	hash, data, readErr := readArtifact(store, artifact.BlobID)
	if readErr != nil {
		return facts, readErr
	}
	facts.SHA256 = hash
	if facts.Width == 0 || facts.Height == 0 {
		config, _, decodeErr := image.DecodeConfig(bytes.NewReader(data))
		if decodeErr != nil {
			facts.ProbeError = "image decode: " + decodeErr.Error()
		} else {
			facts.Width, facts.Height = config.Width, config.Height
		}
	}
	return facts, nil
}

func runVideo(baseURL, apiKey, model string, store *layerfs.Store, fetcher mediaadapter.AssetFetcher, client *http.Client, capture *taskCapture, facts runFacts) (runFacts, error) {
	provider, err := mediaadapter.NewTaskJobVideoProvider(mediaadapter.TaskJobVideoConfig{
		BaseURL:      baseURL,
		APIKey:       apiKey,
		Model:        model,
		Store:        store,
		Client:       client,
		Journal:      &mediaadapter.LayerFSVideoJobJournal{Dir: filepath.Join(store.Root(), "e2e-video-jobs")},
		PollInterval: 5 * time.Second,
		JobTimeout:   15 * time.Minute,
	})
	if err != nil {
		return facts, err
	}
	adapter := &mediaadapter.VideoAdapter{
		Provider: provider,
		Store:    &mediaadapter.LayerFSStore{Store: store},
		Fetcher:  fetcher,
	}
	request := mediaadapter.VideoRequest{
		Prompt:          strings.TrimSpace(os.Getenv("KEEL_E2E_VIDEO_PROMPT")),
		DurationSeconds: 5,
		AspectRatio:     "16:9",
	}
	ctx := mediaadapter.WithToolCallID(mediaadapter.WithArtifactSession(context.Background(), "e2e-session-video"), "e2e-call-video-1")
	result, err := adapter.Generate(ctx, "e2e-session-video", request)
	if err != nil {
		return facts, err
	}
	if len(result.Videos) != 1 {
		return facts, fmt.Errorf("provider returned %d videos, want 1", len(result.Videos))
	}
	artifact := result.Videos[0]
	facts.BlobID = artifact.BlobID
	facts.Bytes = artifact.Size
	facts.Mime = artifact.Mime
	facts.Usage = result.Usage
	hash, data, readErr := readArtifact(store, artifact.BlobID)
	if readErr != nil {
		return facts, readErr
	}
	facts.SHA256 = hash
	mp4, probeErr := probeMP4(data)
	if probeErr != nil {
		facts.ProbeError = probeErr.Error()
	} else {
		facts.VideoMs = mp4.durationMs
		facts.Width, facts.Height = mp4.width, mp4.height
		facts.FrameCount = mp4.frames
	}
	return facts, nil
}

func readArtifact(store *layerfs.Store, blobID string) (string, []byte, error) {
	hash, err := layerfs.ParseHash(blobID)
	if err != nil {
		return "", nil, err
	}
	object, err := store.Open(hash)
	if err != nil {
		return "", nil, err
	}
	defer func() { _ = object.Close() }()
	if object.Size > mediaadapter.DefaultAssetBytes {
		return "", nil, fmt.Errorf("artifact is %d bytes, over the %d-byte limit", object.Size, mediaadapter.DefaultAssetBytes)
	}
	// The harness may read the artifact into memory (bounded by the asset
	// ceiling) to hash and probe it; this is not the serving path.
	data := make([]byte, 0, object.Size)
	buffer := make([]byte, 32<<10)
	for {
		n, readErr := object.Read(buffer)
		data = append(data, buffer[:n]...)
		if readErr != nil {
			break
		}
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), data, nil
}

type mp4Facts struct {
	width      int
	height     int
	durationMs int64
	frames     int
}

// probeMP4 reads the mvhd/tkhd/stsz boxes: a bounded structural probe, not a
// decode. It is intentionally tolerant (a box it does not know is skipped).
func probeMP4(data []byte) (mp4Facts, error) {
	var facts mp4Facts
	if len(data) < 16 {
		return facts, errors.New("not an MP4 (too short)")
	}
	if string(data[4:8]) != "ftyp" {
		return facts, fmt.Errorf("not an MP4 (ftyp box missing, prefix %q)", string(data[:8]))
	}
	walkBoxes(data, &facts)
	if facts.width == 0 || facts.height == 0 {
		return facts, errors.New("the MP4 has no tkhd dimensions")
	}
	return facts, nil
}

func walkBoxes(data []byte, facts *mp4Facts) {
	for len(data) >= 8 {
		size := int(binary.BigEndian.Uint32(data[0:4]))
		kind := string(data[4:8])
		if size == 1 {
			if len(data) < 16 {
				return
			}
			size = int(binary.BigEndian.Uint64(data[8:16]))
			if size < 16 || size > len(data) {
				return
			}
			descend(kind, data[16:size], facts)
			data = data[size:]
			continue
		}
		if size == 0 {
			descend(kind, data[8:], facts)
			return
		}
		if size < 8 || size > len(data) {
			return
		}
		descend(kind, data[8:size], facts)
		data = data[size:]
	}
}

func descend(kind string, inner []byte, facts *mp4Facts) {
	switch kind {
	case "moov", "trak", "mdia", "minf", "stbl":
		walkBoxes(inner, facts)
	case "mvhd":
		if len(inner) < 20 {
			return
		}
		version := inner[0]
		var timescale uint32
		var duration uint64
		if version == 1 && len(inner) >= 32 {
			timescale = binary.BigEndian.Uint32(inner[20:24])
			duration = binary.BigEndian.Uint64(inner[24:32])
		} else {
			timescale = binary.BigEndian.Uint32(inner[12:16])
			duration = uint64(binary.BigEndian.Uint32(inner[16:20]))
		}
		if timescale > 0 && duration > 0 {
			facts.durationMs = int64(duration) * 1000 / int64(timescale)
		}
	case "tkhd":
		if len(inner) < 16 {
			return
		}
		width := binary.BigEndian.Uint32(inner[len(inner)-8 : len(inner)-4])
		height := binary.BigEndian.Uint32(inner[len(inner)-4:])
		facts.width = int(width >> 16)
		facts.height = int(height >> 16)
	case "stsz":
		if len(inner) >= 16 {
			count := binary.BigEndian.Uint32(inner[12:16])
			if count > 0 && count < 1<<20 {
				facts.frames = int(count)
			}
		}
	}
}
