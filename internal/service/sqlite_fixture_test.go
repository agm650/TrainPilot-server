package service

import "github.com/agm650/TrainPilot-server/internal/store"

// SQLite fixtures may inspect or fault their adapter. Production repositories
// expose only the operations consumed by their service.
func sqliteFixtureRepository(repository any) *store.Store { return repository.(*store.Store) }
