package main

// The board mount's route shape. Storage and surface assembly live in
// board_project.go and are driven by [modules.board]: no KEEL_BOARD_* variable
// is read here. A disabled module keeps the route shape (404 board_disabled)
// without opening storage; an enabled module supplies the surface handlers.

import (
	"net/http"

	"github.com/jixoai/keel/internal/boardintegration"
)

// boardWiring is the board surface as the serve loop mounts it. A disabled
// deployment still supplies handlers (404 board_disabled) so the route shape
// does not change with the flag.
type boardWiring struct {
	API     http.Handler
	Webhook http.Handler
	Surface *boardintegration.Surface
}

// boardWiringForSurface maps an opened board surface onto the handlers the
// serve mux mounts.
func boardWiringForSurface(surface *boardintegration.Surface) *boardWiring {
	if surface == nil {
		return disabledBoardWiring()
	}
	return &boardWiring{API: surface.API(), Webhook: surface.Webhook(), Surface: surface}
}

// disabledBoardWiring keeps the route shape without opening storage.
func disabledBoardWiring() *boardWiring {
	return &boardWiring{
		API:     boardintegration.DisabledHandler(),
		Webhook: boardintegration.DisabledHandler(),
	}
}
