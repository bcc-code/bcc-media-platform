-- name: GetLanguageKeys :many
SELECT code FROM languages WHERE code != '';
