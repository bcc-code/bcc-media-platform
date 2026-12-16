-- +goose Up

-- Asset foreign keys used by the admin assets "linked" checks.
CREATE INDEX IF NOT EXISTS episodes_asset_id_index
    ON public.episodes (asset_id);

CREATE INDEX IF NOT EXISTS episodes_assets_assets_id_index
    ON public.episodes_assets (assets_id);

CREATE INDEX IF NOT EXISTS mediaitems_asset_id_index
    ON public.mediaitems (asset_id);

CREATE INDEX IF NOT EXISTS mediaitems_assets_assets_id_index
    ON public.mediaitems_assets (assets_id);

-- +goose Down
DROP INDEX IF EXISTS episodes_asset_id_index;
DROP INDEX IF EXISTS episodes_assets_assets_id_index;
DROP INDEX IF EXISTS mediaitems_asset_id_index;
DROP INDEX IF EXISTS mediaitems_assets_assets_id_index;
