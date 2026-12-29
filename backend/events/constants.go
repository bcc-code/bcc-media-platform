package events

// Collection of possible sources for events
const (
	SourceMediaBanken    = "mediabanken"
	SourceCloudScheduler = "cloudscheduler"
	SourceApi            = "api"
)

// Collection of possible event types
const (
	TypeAssetDelivered              = "asset.delivered"
	TypeAssetB2Delivered            = "asset.b2.delivered"
	TypeAssetTimedMetadataDelivered = "asset.timedmetadata.delivered"
	TypeRefreshView                 = "view.refresh"
	TypeDirectusEvent               = "directus.event"
	TypeSearchReindex               = "search.reindex"
	TypeTranslationsSync            = "translations.sync"
	TypeExportAnswersToBQ           = "statistics.exportanswers"
	TypeImportShortsScores          = "statistics.importshortsscores"
	TypeExportStart                 = "export.start"
	TypeAssetsCleanup               = "assets.cleanup"
	TypeEpisodeFilesCleanup         = "assets.episodefiles.cleanup"
	TypeAssetsRelink                = "assets.relink"
)
