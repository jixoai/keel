package modelkind

import (
	"fmt"
	"strings"
)

// Modality is one input or output medium. It is deliberately a small closed
// vocabulary: a capability declaring "video" must mean the same thing to the
// attachment dispatcher, the media adapter and the settings UI.
type Modality string

const (
	ModalityText  Modality = "text"
	ModalityImage Modality = "image"
	ModalityVideo Modality = "video"
	ModalityAudio Modality = "audio"
	ModalityPDF   Modality = "pdf"
)

var modalities = []Modality{ModalityText, ModalityImage, ModalityVideo, ModalityAudio, ModalityPDF}

// Modalities returns the modality vocabulary in a stable order.
func Modalities() []Modality {
	return append([]Modality(nil), modalities...)
}

// Valid reports whether m is a known modality.
func (m Modality) Valid() bool {
	for _, known := range modalities {
		if m == known {
			return true
		}
	}
	return false
}

// validateModalities checks one modality list: non-empty when required, no
// duplicates, only allowed values. allowed empty means "any known modality".
func validateModalities(field string, values []Modality, required bool, allowed ...Modality) error {
	if len(values) == 0 {
		if required {
			return fmt.Errorf("%s must declare at least one modality", field)
		}
		return nil
	}
	allow := make(map[Modality]struct{}, len(allowed))
	for _, value := range allowed {
		allow[value] = struct{}{}
	}
	seen := make(map[Modality]struct{}, len(values))
	for i, value := range values {
		if !value.Valid() {
			return fmt.Errorf("%s[%d] %q is not a modality (want %s)", field, i, value, joinModalities(modalities))
		}
		if len(allowed) > 0 {
			if _, ok := allow[value]; !ok {
				return fmt.Errorf("%s[%d] %q is not allowed for this kind (allowed: %s)", field, i, value, joinModalities(allowed))
			}
		}
		if _, duplicate := seen[value]; duplicate {
			return fmt.Errorf("%s[%d] %q is duplicated", field, i, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func hasModality(values []Modality, want Modality) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func joinModalities(values []Modality) string {
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = string(value)
	}
	return strings.Join(out, "|")
}
