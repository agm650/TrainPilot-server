package api

import "github.com/agm650/TrainPilot-server/internal/store"

// Deliberately partial SQLite fixtures retain adapter access for setup and
// fault injection; HTTP consumers do not gain those implementation methods.
func sqliteFixtureRepository(repository any) *store.Store { return repository.(*store.Store) }
