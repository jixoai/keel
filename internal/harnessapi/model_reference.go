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
	"net/http"
	"strings"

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
	Results []modelkind.ReferenceMatch `json:"results"`
	// Kinds publishes the closed model-kind vocabulary the document schema
	// accepts, so a client renders its kind picker from data instead of a
	// hard-coded list.
	Kinds []string `json:"kinds"`
}

// referenceModel implements GET /v1/models/reference?modelId=<id>[&modelId=<id>].
//
// Multiple modelId parameters answer a batch (a Provider editor pasting a
// discovered lineup needs every row in one round trip); a repeated id answers
// the same entry once per query position, which keeps the client's row
// alignment trivial. The cap is modelReferenceBatchLimit so one request cannot
// turn into an unbounded scan.
func (s *Server) referenceModel(w http.ResponseWriter, r *http.Request) {
	if _, ok := tenantFrom(w, r); !ok {
		return
	}
	queries := r.URL.Query()["modelId"]
	if len(queries) == 0 {
		writeErr(w, http.StatusBadRequest, errors.New("modelId is required"))
		return
	}
	if len(queries) > modelReferenceBatchLimit {
		writeErr(w, http.StatusBadRequest, errors.New("at most 64 modelId parameters are accepted per request"))
		return
	}
	results := make([]modelkind.ReferenceMatch, 0, len(queries))
	for _, query := range queries {
		modelID := strings.TrimSpace(query)
		if modelID == "" {
			// One blank entry in a batch is refused as a whole: answering it
			// with a miss would let a client mistake a malformed request for
			// "unknown model".
			writeErr(w, http.StatusBadRequest, errors.New("modelId must not be empty"))
			return
		}
		results = append(results, modelkind.ModelReference(modelID))
	}
	writeJSON(w, http.StatusOK, modelsReferenceResponse{
		Query:   queries[0],
		Results: results,
		Kinds:   modelkind.KindTokens(),
	})
}

// modelReferenceBatchLimit bounds one reference request.
const modelReferenceBatchLimit = 64
