-- +goose Up
-- App users scrubbed for GDPR and blocked from being re-created. Only the sha256 hex digest of the id is stored.
CREATE TABLE users.blocked_users
(
    id            uuid        NOT NULL DEFAULT gen_random_uuid(),
    identity_hash text        NOT NULL,
    note          text,
    blocked_by    text        NOT NULL,
    blocked_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (id),
    UNIQUE (identity_hash)
);

GRANT SELECT, INSERT, DELETE ON TABLE users.blocked_users TO api;

GRANT DELETE ON TABLE users.users, users.profiles, users.devices, users.progress, users.media_progress,
    users.taskanswers, users.achievements, users.surveyquestionanswers, users.collections,
    users.collectionentries, users.subscriptions, users.exports TO api;

-- +goose Down
DROP TABLE users.blocked_users;
