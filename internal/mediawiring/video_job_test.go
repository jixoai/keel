package mediawiring

// OpenAI videos async job tests (issue jixoai/keel#133, PR3): the production
// Build must wire the job wire (create -> poll -> content), not the legacy
// synchronous path, and a layerfs sha256: image returned by an earlier media
// tool must reach the job as an input_reference data URL (i2v).

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/jixoai/keel/internal/mediaadapter"
)

func TestBuildWiresOpenAIVideoJobsAndResolvesLayerFSInputs(t *testing.T) {
	var mu sync.Mutex
	var createBody map[string]any
	var creates, polls, contents int
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/videos":
			mu.Lock()
			creates++
			_ = json.NewDecoder(r.Body).Decode(&createBody)
			mu.Unlock()
			if got := r.Header.Get("Authorization"); got != "Bearer vid-key" {
				t.Errorf("job create authorization = %q", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"id":"vid-job","object":"video","status":"queued","model":"vid-1"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/vid-job":
			mu.Lock()
			polls++
			index := polls
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if index == 1 {
				_, _ = io.WriteString(w, `{"id":"vid-job","status":"in_progress","progress":50}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"vid-job","status":"completed","model":"vid-1","seconds":"4","size":"1280x720"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/videos/vid-job/content":
			mu.Lock()
			contents++
			mu.Unlock()
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write([]byte("job-mp4"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store := openArtifactStore(t)
	image := []byte("\x89PNG\r\n\x1a\njob-wiring-image")
	imageHash, _, err := store.PutBytes(image)
	if err != nil {
		t.Fatal(err)
	}
	result := Build(Options{
		Models:     mediaDocument(server.URL),
		Credential: credentialLookup(map[string]string{"IMG_KEY": "img-key", "VID_KEY": "vid-key"}),
		Artifacts:  store,
		Fetcher:    mediaadapter.NewHTTPFetcherWithOptions(mediaadapter.HTTPFetcherOptions{AllowPrivateHosts: true}),
	})
	if !result.Wired(FamilyVideo) {
		t.Fatalf("video family is not wired: %+v", result.Families[FamilyVideo])
	}

	arguments := `{"prompt":"animate this","duration":4,"resolution":"768p","image_url":"` + imageHash.Prefixed() + `"}`
	outcome := runTool(t, result.Tools, "video_generate", arguments, "session-job")
	if outcome.IsError {
		t.Fatalf("video_generate failed: %s", contentText(t, outcome.Result))
	}
	output := decodeVideoOutput(t, outcome)
	if output.Model != "vid-1" || len(output.Videos) != 1 {
		t.Fatalf("output = %+v", output)
	}
	if got := string(readArtifact(t, store, output.Videos[0].BlobID)); got != "job-mp4" {
		t.Fatalf("artifact bytes = %q", got)
	}
	if output.Videos[0].Width != 1280 || output.Videos[0].Height != 720 || output.Videos[0].DurationMillis != 4000 {
		t.Fatalf("artifact facts = %+v", output.Videos[0])
	}

	mu.Lock()
	defer mu.Unlock()
	if creates != 1 || polls != 2 || contents != 1 {
		t.Fatalf("job requests = create %d poll %d content %d", creates, polls, contents)
	}
	if createBody["model"] != "vid-1" || createBody["prompt"] != "animate this" {
		t.Fatalf("create body = %+v", createBody)
	}
	if createBody["seconds"] != "4" || createBody["resolution"] != "768p" {
		t.Fatalf("create shape = %+v (seconds must be a string, resolution not size)", createBody)
	}
	if _, exists := createBody["size"]; exists {
		t.Fatalf("create body sent size: %+v", createBody)
	}
	reference, _ := createBody["input_reference"].(map[string]any)
	want := "data:image/png;base64," + base64.StdEncoding.EncodeToString(image)
	if reference["image_url"] != want {
		t.Fatalf("input_reference.image_url = %q, want %q", reference["image_url"], want)
	}
	if strings.Contains(mustMarshal(createBody), "job-wiring-image") {
		t.Fatalf("create body leaked raw image bytes: %+v", createBody)
	}
}

func mustMarshal(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
