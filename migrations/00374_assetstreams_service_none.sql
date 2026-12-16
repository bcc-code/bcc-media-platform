-- +goose Up
-- "none" for streams served without a media service; "b2" is what the B2
-- ingest writes (common.StorageB2), so those streams show their value.
UPDATE directus_fields
SET options = '{"choices":[{"text":"mediapackage","value":"mediapackage"},{"text":"azure_media_services","value":"azure_media_services"},{"text":"b2","value":"b2"},{"text":"none","value":"none"}]}'
WHERE collection = 'assetstreams'
  AND field = 'service';

-- +goose Down
UPDATE directus_fields
SET options = '{"choices":[{"text":"mediapackage","value":"mediapackage"},{"text":"azure_media_services","value":"azure_media_services"}]}'
WHERE collection = 'assetstreams'
  AND field = 'service';
