package events

// AssetDelivered is the event originating from MEDIABANKEN notifying the system
// That an update for a VOD episode is available on the storage.
// Note that this may trigger a creation of a new Episode as required
type AssetDelivered struct {
	JSONMetaPath string `json:"jsonMetaPath"`
}

type AssetTimedMetadataDelivered struct {
	VXID     string `json:"vxID"`
	JSONPath string `json:"jsonPath"`
}

// RefreshView is an event requestig refresh of a view in the DB
// This is a generic event and the ViewName should be checked against a list of
// known views to prevent potential abuse
type RefreshView struct {
	ViewName string `json:"viewName"`
	Force    bool   `json:"force"`
}

// AssetsCleanup runs as a dry run unless DryRun is explicitly false.
type AssetsCleanup struct {
	DryRun     *bool `json:"dryRun"`
	Limit      int   `json:"limit"`
	MinAgeDays int   `json:"minAgeDays"` // 0 is the default of 30
}

// EpisodeFilesCleanup runs as a dry run unless DryRun is explicitly false.
type EpisodeFilesCleanup struct {
	DryRun *bool `json:"dryRun"`
	Limit  int   `json:"limit"`
}

// AssetsRelink runs as a dry run unless DryRun is explicitly false.
type AssetsRelink struct {
	DryRun *bool `json:"dryRun"`
	Limit  int   `json:"limit"`
	// AssetIDs limits the run to these assets (old or new id); empty means all.
	AssetIDs []int32 `json:"assetIds"`
	// Seconds, inclusive; 0 means no limit. MaxDuration 59 selects shorts.
	MinDuration int `json:"minDuration"`
	MaxDuration int `json:"maxDuration"`
	// Revert links back to the MediaPackage assets.
	Revert bool `json:"revert"`
}

type StartExport struct {
	ExportID string `json:"exportId"`
}
