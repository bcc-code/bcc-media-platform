package common

// Encoding describes how a non-MediaPackage encoding is served: static HLS in a
// folder, fetched by the stream-proxy from the origin named here.
type Encoding struct {
	// Origin is the stream-proxy origin (JWT `origin` claim); it must match a
	// name in the stream-proxy's origin config.
	Origin string
	// Downloadable marks streams the apps may download for offline use.
	Downloadable bool
}

// Encodings maps assets.encoding_version to its Encoding. Versions not listed
// are MediaPackage.
var Encodings = map[string]Encoding{
	EncodingVersionB2V1: {Origin: "b2", Downloadable: true},
}
