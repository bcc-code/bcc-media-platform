package graph

import "github.com/bcc-code/bcc-media-platform/backend/graph/api/model"

// Served by the web app from web/public.
const bccMediaAvatarURL = "https://app.bcc.media/bcc-media-avatar.png"

// All playlists are editorial until user playlists exist.
func playlistOwner() *model.PlaylistOwner {
	avatar := bccMediaAvatarURL
	return &model.PlaylistOwner{DisplayName: "BCC Media", Avatar: &avatar}
}
