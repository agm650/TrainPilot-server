package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/agm650/TrainPilot-server/internal/events"
	"github.com/agm650/TrainPilot-server/internal/model"
	"github.com/agm650/TrainPilot-server/internal/service"
)

type signalResource[T any] struct {
	path    string
	id      func(T) string
	get     func(context.Context, string) (T, error)
	create  func(context.Context, T) error
	update  func(context.Context, T) error
	remove  func(context.Context, string) error
	prepare func(context.Context, T) (T, error)
	signal  func(T) *model.SignalDefinition
}

func (s *Server) registerSignalConfigurationRoutes() {
	// Resolve the repository at request time so intentionally partial fixtures
	// can register the router without a persistence implementation.
	signals := signalResourceHandlers(s, signalResource[model.SignalDefinition]{
		path:    "signals",
		id:      func(v model.SignalDefinition) string { return v.ID },
		get:     func(ctx context.Context, id string) (model.SignalDefinition, error) { return s.store.Signal(ctx, id) },
		create:  func(ctx context.Context, value model.SignalDefinition) error { return s.store.CreateSignal(ctx, value) },
		update:  func(ctx context.Context, value model.SignalDefinition) error { return s.store.UpdateSignal(ctx, value) },
		remove:  func(ctx context.Context, id string) error { return s.store.DeleteSignal(ctx, id) },
		prepare: s.prepareSignal,
		signal:  func(v model.SignalDefinition) *model.SignalDefinition { return &v },
	})
	profiles := signalResourceHandlers(s, signalResource[model.SignalProfile]{
		path: "signal-profiles",
		id:   func(v model.SignalProfile) string { return v.ID },
		get: func(ctx context.Context, id string) (model.SignalProfile, error) {
			return s.store.SignalProfile(ctx, id)
		},
		create: func(ctx context.Context, value model.SignalProfile) error {
			return s.store.CreateSignalProfile(ctx, value)
		},
		update: func(ctx context.Context, value model.SignalProfile) error {
			return s.store.UpdateSignalProfile(ctx, value)
		},
		remove: func(ctx context.Context, id string) error { return s.store.DeleteSignalProfile(ctx, id) },
		prepare: func(ctx context.Context, v model.SignalProfile) (model.SignalProfile, error) {
			old, lookupErr := s.store.SignalProfile(ctx, v.ID)
			if lookupErr == nil && old.OwnerSignalID != "" {
				if v.OwnerSignalID != "" && old.OwnerSignalID != v.OwnerSignalID || v.SourceProfileID != "" && old.SourceProfileID != v.SourceProfileID {
					return v, fmt.Errorf("%w: profile ownership is server managed", model.ErrInvalidSignalProfile)
				}
				v.OwnerSignalID, v.SourceProfileID = old.OwnerSignalID, old.SourceProfileID
			} else if v.OwnerSignalID != "" {
				return v, fmt.Errorf("%w: profile ownership is server managed", model.ErrInvalidSignalProfile)
			}
			v = model.NormalizeSignalProfile(v)
			return v, model.ValidateSignalProfile(v)
		},
	})
	decoders := signalResourceHandlers(s, signalResource[model.SignalDecoderProfile]{
		path: "signal-decoder-profiles",
		id:   func(v model.SignalDecoderProfile) string { return v.ID },
		get: func(ctx context.Context, id string) (model.SignalDecoderProfile, error) {
			return s.store.SignalDecoderProfile(ctx, id)
		},
		create: func(ctx context.Context, value model.SignalDecoderProfile) error {
			return s.store.CreateSignalDecoderProfile(ctx, value)
		},
		update: func(ctx context.Context, value model.SignalDecoderProfile) error {
			return s.store.UpdateSignalDecoderProfile(ctx, value)
		},
		remove: func(ctx context.Context, id string) error { return s.store.DeleteSignalDecoderProfile(ctx, id) },
		prepare: func(_ context.Context, v model.SignalDecoderProfile) (model.SignalDecoderProfile, error) {
			return v, model.ValidateSignalDecoderProfile(v)
		},
	})
	s.mux.Handle("POST /api/v1/signals", s.requireAuth(signals.create))
	s.mux.Handle("PUT /api/v1/signals/{id}", s.requireAuth(signals.update))
	s.mux.Handle("DELETE /api/v1/signals/{id}", s.requireAuth(signals.remove))
	s.mux.Handle("GET /api/v1/signal-profiles/{id}", s.requireAuth(profiles.get))
	s.mux.Handle("POST /api/v1/signal-profiles", s.requireAuth(profiles.create))
	s.mux.Handle("PUT /api/v1/signal-profiles/{id}", s.requireAuth(profiles.update))
	s.mux.Handle("DELETE /api/v1/signal-profiles/{id}", s.requireAuth(profiles.remove))
	s.mux.Handle("GET /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.get))
	s.mux.Handle("POST /api/v1/signal-decoder-profiles", s.requireAuth(decoders.create))
	s.mux.Handle("PUT /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.update))
	s.mux.Handle("DELETE /api/v1/signal-decoder-profiles/{id}", s.requireAuth(decoders.remove))
	s.mux.Handle("GET /api/v1/signal-decoder-profiles", s.requireAuth(http.HandlerFunc(s.listSignalDecoderProfiles)))
	s.mux.Handle("GET /api/v1/signal-profile-presets", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		writeJSON(w, 200, map[string]any{"items": []model.SignalProfile{model.SNCFBAL3Profile(), model.SNCFBAL3WithDarkProfile(), model.Decorative9Profile(), model.SNCFManoeuvre2Profile(), model.SNCFTID3Profile(), model.SNCFBAL4Profile()}})
	})))
	s.mux.Handle("GET /api/v1/signal-decoder-profile-presets", s.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		writeJSON(w, 200, map[string]any{"items": []model.SignalDecoderProfile{model.ATtiny85TargetAProfile()}})
	})))
}

func (s *Server) prepareSignal(ctx context.Context, v model.SignalDefinition) (model.SignalDefinition, error) {
	profiles, _, decoders, err := s.store.SignalConfigurationWithDecoders(ctx)
	if err != nil {
		return v, err
	}
	v, err = model.ResolveSignalDecoderProfile(v, decoders)
	if err != nil {
		return v, err
	}
	for _, p := range profiles {
		if p.ID == v.ProfileID {
			if v.ProfileConfiguration != nil {
				configured := model.NormalizeSignalProfile(*v.ProfileConfiguration)
				if p.OwnerSignalID == v.ID {
					if configured.OwnerSignalID != "" && configured.OwnerSignalID != p.OwnerSignalID || configured.SourceProfileID != "" && configured.SourceProfileID != p.SourceProfileID {
						return v, fmt.Errorf("%w: profile ownership is server managed", model.ErrInvalidSignalProfile)
					}
					configured.OwnerSignalID, configured.SourceProfileID = p.OwnerSignalID, p.SourceProfileID
				} else if configured.OwnerSignalID != "" || configured.SourceProfileID != "" {
					return v, fmt.Errorf("%w: profile ownership is server managed", model.ErrInvalidSignalProfile)
				}
				p = configured
				v.ProfileConfiguration = &configured
			}
			for _, decoder := range decoders {
				if decoder.ID == v.Endpoint.DecoderProfileID {
					if err := model.ValidateSignalDecoderCompatibility(p, decoder); err != nil {
						return v, err
					}
				}
			}
			return model.NormalizeSignalDefinition(v, p)
		}
	}
	if v.ProfileConfiguration != nil {
		if v.ProfileConfiguration.OwnerSignalID != "" || v.ProfileConfiguration.SourceProfileID != "" {
			return v, fmt.Errorf("%w: profile ownership is server managed", model.ErrInvalidSignalProfile)
		}
		return model.NormalizeSignalDefinition(v, *v.ProfileConfiguration)
	}
	return v, fmt.Errorf("%w: unknown signal profile", model.ErrInvalidSignal)
}

func (s *Server) listSignalDecoderProfiles(w http.ResponseWriter, r *http.Request) {
	if !s.signalReadAllowed(w, r) {
		return
	}
	items, err := s.store.ListSignalDecoderProfiles(r.Context())
	if err != nil {
		writeOperationProblem(w, err, "signal_decoder_profiles_failed")
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) signalConfigureAllowed(w http.ResponseWriter, r *http.Request) bool {
	if !service.Allowed(userFrom(r).Role, service.PermissionConfigure) {
		writeOperationProblem(w, service.ErrPermissionDenied, "permission_denied")
		return false
	}
	return true
}

func (s *Server) applySignalConfiguration(ctx context.Context, id string, next *model.SignalDefinition, resource, resourceID string, candidate any, apply func() error) error {
	s.configurationMu.Lock()
	defer s.configurationMu.Unlock()
	before, err := s.presentationRevision(ctx)
	if err != nil {
		return err
	}
	write := apply
	apply = func() error {
		if err := write(); err != nil {
			return err
		}
		after, err := s.presentationRevision(ctx)
		if err != nil {
			return err
		}
		if before != after {
			s.events.Publish(events.LayoutPresentationChanged, model.LayoutPresentationChanged{Revision: after})
		}
		return nil
	}
	if resource != "signals" {
		definitions, err := s.store.ListSignals(ctx)
		if err != nil {
			return err
		}
		used := false
		for _, d := range definitions {
			used = used || resource == "signal-profiles" && d.ProfileID == resourceID || resource == "signal-decoder-profiles" && d.Endpoint.DecoderProfileID == resourceID
		}
		if !used {
			return apply()
		}
		if p, ok := candidate.(model.SignalProfile); ok {
			old, err := s.store.SignalProfile(ctx, resourceID)
			if err == nil && signalPresentationOnlyChange(old, p) {
				return apply()
			}
		}
	} else if d, ok := candidate.(model.SignalDefinition); ok && d.ProfileConfiguration != nil {
		old, err := s.store.Signal(ctx, resourceID)
		if err == nil && old.ProfileID == d.ProfileID {
			p, err := s.store.SignalProfile(ctx, old.ProfileID)
			comparison := d
			comparison.ProfileConfiguration = nil
			a, _ := json.Marshal(old)
			b, _ := json.Marshal(comparison)
			if err == nil && p.OwnerSignalID == d.ID && bytes.Equal(a, b) && signalPresentationOnlyChange(p, *d.ProfileConfiguration) {
				return apply()
			}
		}
	}
	if runtime := s.signals.Load(); runtime != nil {
		return runtime.ApplySignalConfiguration(ctx, id, next, apply)
	}
	return apply()
}

func signalPresentationOnlyChange(a, b model.SignalProfile) bool {
	a.ClientPresentation, b.ClientPresentation = nil, nil
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

type signalHandlers struct{ get, create, update, remove http.HandlerFunc }

func signalResourceHandlers[T any](s *Server, ops signalResource[T]) signalHandlers {
	get := func(w http.ResponseWriter, r *http.Request) {
		if !s.signalReadAllowed(w, r) {
			return
		}
		value, err := ops.get(r.Context(), r.PathValue("id"))
		if err != nil {
			writeOperationProblem(w, err, "signal_resource_not_found")
			return
		}
		writeJSON(w, 200, value)
	}
	write := func(create bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !s.signalConfigureAllowed(w, r) {
				return
			}
			var value T
			if !decodeJSON(w, r, &value) {
				return
			}
			id := ops.id(value)
			if !create && id != r.PathValue("id") {
				writeProblem(w, 400, "validation_failed", "body id must match path id")
				return
			}
			if !create {
				if _, err := ops.get(r.Context(), id); err != nil {
					writeOperationProblem(w, err, "signal_resource_not_found")
					return
				}
			}
			value, err := ops.prepare(r.Context(), value)
			if err != nil {
				writeOperationProblem(w, err, "signal_configuration_invalid")
				return
			}
			retireID := ""
			var next *model.SignalDefinition
			if !create && ops.signal != nil {
				retireID = id
				next = ops.signal(value)
			}
			err = s.applySignalConfiguration(r.Context(), retireID, next, ops.path, id, value, func() error {
				changed := true
				if !create {
					old, err := ops.get(r.Context(), id)
					if err != nil {
						return err
					}
					a, err := json.Marshal(old)
					if err != nil {
						return err
					}
					b, err := json.Marshal(value)
					if err != nil {
						return err
					}
					changed = !bytes.Equal(a, b)
				}
				var err error
				if create {
					err = ops.create(r.Context(), value)
				} else {
					err = ops.update(r.Context(), value)
				}
				if err == nil && changed {
					operation := "updated"
					if create {
						operation = "created"
					}
					s.events.Publish(events.SignalConfigurationChanged, model.SignalConfigurationChanged{Resource: ops.path, ID: id, Operation: operation})
				}
				if err == nil {
					value, err = ops.get(r.Context(), id)
				}
				return err
			})
			if err != nil {
				writeOperationProblem(w, err, "signal_configuration_failed")
				return
			}
			status := http.StatusOK
			if create {
				status = http.StatusCreated
			}
			writeJSON(w, status, value)
		}
	}
	remove := func(w http.ResponseWriter, r *http.Request) {
		if !s.signalConfigureAllowed(w, r) {
			return
		}
		id := r.PathValue("id")
		if _, err := ops.get(r.Context(), id); err != nil {
			writeOperationProblem(w, err, "signal_resource_not_found")
			return
		}
		retireID := ""
		if ops.signal != nil {
			retireID = id
		}
		if err := s.applySignalConfiguration(r.Context(), retireID, nil, ops.path, id, nil, func() error {
			if err := ops.remove(r.Context(), id); err != nil {
				return err
			}
			s.events.Publish(events.SignalConfigurationChanged, model.SignalConfigurationChanged{Resource: ops.path, ID: id, Operation: "deleted"})
			return nil
		}); err != nil {
			writeOperationProblem(w, err, "signal_configuration_failed")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
	return signalHandlers{get: get, create: write(true), update: write(false), remove: remove}
}
