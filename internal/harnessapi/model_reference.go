package harnessapi

// The model reference surface (change keel-model-taxonomy): one read-only
// endpoint that answers "what does the repository know about this model id".
//
// It is deliberately a sibling of GET /v1/models rather than part of the
// settings write path: a Provider editor, a Bot model picker and the OwnerBot
// all need the same "reference values for an unknown model" answer, and none
// of them may invent capability facts from a model name. The answer carries
// matched/matchedBy and the entry's confidence, so a consumer can label
// approximate values as 参考值 instead of treating them as confirmed.
//
// Permission: model.read — the same key GET /v1/models and GET /v1/providers
// already carry (see internal/accessgate/matrix.go). The endpoint reveals no
// credential, no tenant document and no provider instance: it reads a
// compiled-in, repo-maintained table.

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jixoai/keel/internal/logsafe"
	"github.com/jixoai/keel/internal/modelkind"
)

// modelsReferenceResponse is the GET /v1/models/reference body.
//
// A miss is a successful read with Matched=false, not 404: the question
// "closest reference entry for this id" has a well-formed answer ("none"),
// and an editor must be able to render the 未识别 state without treating a
// normal outcome as an error. Reference is nil on a miss, so a client cannot
// read capability values that were never published.
type modelsReferenceResponse struct {
	Query   string                     `json:"query"`
	Kind    string                     `json:"kind,omitempty"`
	Results []modelkind.ReferenceMatch `json:"results"`
	// Kinds publishes the closed model-kind vocabulary the document schema
	// accepts, so a client renders its kind picker from data instead of a
	// hard-coded list.
	Kinds []string `json:"kinds"`
}

// referenceModel implements
// GET /v1/models/reference?modelId=<id>[&modelId=<id>][&kind=<kind>].
//
// Multiple modelId parameters answer a batch (a Provider editor pasting a
// discovered lineup needs every row in one round trip); a repeated id answers
// the same entry once per query position, which keeps the client's row
// alignment trivial. The cap is modelReferenceBatchLimit so one request cannot
// turn into an unbounded scan.
//
// kind is optional and applies to the whole batch: when present, candidates of
// another kind are refused (a text query never resolves to an ASR entry) and
// token-overlap matching is enabled; when absent, identity matches answer with
// kindMatched:false and approximate matching is refused, because a name
// similarity does not state a kind.
func (s *Server) referenceModel(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	query := r.URL.Query()
	queries := query["modelId"]
	if len(queries) == 0 {
		writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("modelId is required"))
		return
	}
	if len(queries) > modelReferenceBatchLimit {
		writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest,
			fmt.Errorf("at most %d modelId parameters are accepted per request", modelReferenceBatchLimit))
		return
	}
	var kind modelkind.Kind
	rawKinds := query["kind"]
	switch len(rawKinds) {
	case 0:
		// No kind declared: identity matches answer with kindMatched:false and
		// approximate matching is refused.
	case 1:
		raw := rawKinds[0]
		if strings.TrimSpace(raw) == "" {
			// A blank-but-present kind is a malformed request, not "no kind":
			// treating it as absent would silently ignore the parameter.
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("kind must not be empty"))
			return
		}
		parsed, err := modelkind.ParseKind(raw)
		if err != nil {
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest,
				fmt.Errorf("kind: %w", err))
			return
		}
		kind = parsed
	default:
		// One lookup asks one kind question; a repeated kind has no defined
		// answer, so it is refused rather than resolved to the first value.
		writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest,
			errors.New("at most one kind parameter is accepted per request"))
		return
	}
	results := make([]modelkind.ReferenceMatch, 0, len(queries))
	trimmed := make([]string, 0, len(queries))
	for _, raw := range queries {
		modelID := strings.TrimSpace(raw)
		if modelID == "" {
			// One blank entry in a batch is refused as a whole: answering it
			// with a miss would let a client mistake a malformed request for
			// "unknown model".
			writeErrCode(w, http.StatusBadRequest, referenceCodeInvalidRequest, errors.New("modelId must not be empty"))
			return
		}
		trimmed = append(trimmed, modelID)
		results = append(results, modelkind.ModelReferenceForKind(modelID, kind))
	}
	writeJSON(w, http.StatusOK, modelsReferenceResponse{
		Query:   trimmed[0],
		Kind:    string(kind),
		Results: results,
		Kinds:   modelkind.KindTokens(),
	})
}

// reference error codes. They are stable tokens (not prose) so a client can
// branch on the failure without parsing the message; invalid_request is the
// same code the rest of the settings surface uses for a malformed body.
const (
	referenceCodeInvalidRequest = "invalid_request"
)

// writeErrCode is writeErr with a stable machine-readable code. It masks the
// same credential-shaped substrings as writeErr, because every error body of
// this surface must pass through one redaction point.
func writeErrCode(w http.ResponseWriter, status int, code string, err error) {
	writeJSON(w, status, map[string]any{
		"error": logsafe.Redact(err.Error()),
		"code":  code,
	})
}

// modelReferenceBatchLimit bounds one reference request.
const modelReferenceBatchLimit = 64
