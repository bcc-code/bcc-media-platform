-- +goose Up
UPDATE directus_fields
SET options = '{"choices":[{"text":"btv","value":"btv"},{"text":"azure_media_services","value":"azure_media_services"},{"text":"bccm-b2-v1","value":"bccm-b2-v1"}]}'
WHERE collection = 'assets'
  AND field = 'encoding_version';

-- +goose Down
UPDATE directus_fields
SET options = '{"choices":[{"text":"btv","value":"btv"},{"text":"azure_media_services","value":"azure_media_services"}]}'
WHERE collection = 'assets'
  AND field = 'encoding_version';
