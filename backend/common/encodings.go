package common

// Encoding describes how a non-MediaPackage encoding is served: static HLS in a
// folder, fetched by the stream-proxy from the CDN named here.
type Encoding struct {
	// CDN is the stream-proxy CDN (JWT `cdn` claim); it must match a name in
	// the stream-proxy's CDNs config.
	CDN string
	// Downloadable marks streams the apps may download for offline use.
	Downloadable bool
}

// Encodings maps assets.encoding_version to its Encoding. Versions not listed
// are MediaPackage.
var Encodings = map[string]Encoding{
	EncodingVersionB2V1: {CDN: "b2", Downloadable: true},
}
