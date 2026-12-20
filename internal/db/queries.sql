-- name: AddSessionEvent :exec
INSERT INTO session_events (at, provider, session_id, action, result, actor, artifact, reason, package)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListSessionEvents :many
SELECT * FROM session_events
WHERE provider = ? AND session_id = ?
ORDER BY id;

-- name: ListLifecycleEventsSince :many
SELECT * FROM session_events
WHERE at >= ? AND result = 'ok' AND action IN ('session.launch', 'session.stop', 'session.reap', 'session.extend')
ORDER BY id;

-- name: CreateUser :exec
INSERT INTO users (id, handle, email, name, role, created_at, kind)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: GetUser :one
SELECT * FROM users WHERE id = ?;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = ?;

-- name: ListUsers :many
SELECT users.*, (SELECT COUNT(*) FROM user_identities WHERE user_identities.user_id = users.id) AS identities
FROM users
ORDER BY role = '' DESC, created_at;

-- name: UpdateUser :exec
UPDATE users
SET email = ?, name = ?, role = ?, max_sessions = ?, max_session_ttl = ?, recordings_quota = ?, app_data_quota = ?, references_quota = ?, media_quota = ?
WHERE id = ?;

-- name: RenameUser :exec
UPDATE users SET name = ? WHERE id = ?;

-- name: TouchUser :exec
UPDATE users SET last_seen_at = ? WHERE id = ?;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = ?;

-- name: CountAdmins :one
SELECT COUNT(*) FROM users WHERE role = 'admin' AND kind = 'person';

-- name: SetUserRole :exec
UPDATE users SET role = ? WHERE id = ?;

-- name: GetIdentity :one
SELECT * FROM user_identities WHERE provider = ? AND subject = ?;

-- name: ListIdentities :many
SELECT * FROM user_identities WHERE user_id = ? ORDER BY created_at, provider;

-- name: CountIdentities :one
SELECT COUNT(*) FROM user_identities WHERE user_id = ?;

-- name: AddIdentity :exec
INSERT INTO user_identities (provider, subject, user_id, label, created_at, last_used_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: UseIdentity :exec
UPDATE user_identities SET label = ?, last_used_at = ? WHERE provider = ? AND subject = ?;

-- name: DeleteIdentity :execrows
DELETE FROM user_identities WHERE user_id = ? AND provider = ?;

-- name: ListDNSPresets :many
SELECT * FROM dns_presets
WHERE owner = ?
ORDER BY updated_at DESC, id;

-- name: GetDNSPreset :one
SELECT * FROM dns_presets WHERE id = ? AND owner = ?;

-- name: CountDNSPresets :one
SELECT count(*) FROM dns_presets WHERE owner = ?;

-- name: CreateDNSPreset :exec
INSERT INTO dns_presets (id, owner, name, settings, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?);

-- name: UpdateDNSPreset :execrows
UPDATE dns_presets SET name = ?, settings = ?, updated_at = ?
WHERE id = ? AND owner = ?;

-- name: DeleteDNSPreset :execrows
DELETE FROM dns_presets WHERE id = ? AND owner = ?;

-- name: GetNetworkRoute :one
SELECT route FROM network_routes WHERE provider = ? AND location = ?;

-- name: PutNetworkRoute :exec
INSERT INTO network_routes (provider, location, route, measured_at) VALUES (?, ?, ?, ?)
ON CONFLICT (provider, location) DO UPDATE SET route = excluded.route, measured_at = excluded.measured_at
WHERE excluded.measured_at > network_routes.measured_at;

-- name: GetNetworkBackends :one
SELECT backends FROM network_backends WHERE owner = ? AND package = ?;

-- name: PutNetworkBackends :exec
INSERT INTO network_backends (owner, package, backends, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (owner, package) DO UPDATE SET backends = excluded.backends, updated_at = excluded.updated_at;


-- name: CreateAccessToken :exec
INSERT INTO access_tokens (id, user_id, token_hash, name, scopes, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ListAccessTokens :many
SELECT * FROM access_tokens WHERE user_id = ? ORDER BY created_at DESC, rowid DESC;

-- name: GetAccessTokenByHash :one
SELECT * FROM access_tokens WHERE token_hash = ?;

-- name: TouchAccessToken :exec
UPDATE access_tokens SET last_used_at = ? WHERE id = ?;

-- name: DeleteAccessToken :execrows
DELETE FROM access_tokens WHERE id = ? AND user_id = ?;

-- name: CountAccessTokens :one
SELECT COUNT(*) FROM access_tokens WHERE user_id = ?;
