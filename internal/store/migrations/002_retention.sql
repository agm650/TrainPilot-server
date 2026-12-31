ALTER TABLE control_leases ADD COLUMN released_at TEXT;
CREATE INDEX idx_leases_session ON control_leases(session_id);
CREATE INDEX idx_routes_session ON routes(reserved_by_session);
CREATE INDEX idx_audit_actor ON audit_events(actor_type,actor_id);
CREATE INDEX idx_audit_target ON audit_events(target_type,target_id);
CREATE INDEX idx_audit_retention ON audit_events(occurred_at COLLATE trainpilot_instant,id);
CREATE INDEX idx_lease_retention ON control_leases(state,released_at COLLATE trainpilot_instant,id);
CREATE INDEX idx_session_revoked_retention ON sessions(revoked_at COLLATE trainpilot_instant,id);
CREATE INDEX idx_session_expiry_retention ON sessions(refresh_expires_at COLLATE trainpilot_instant,id);
