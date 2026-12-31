# Delivering packaged media on B2

For **re-packer** and **bccm-flows**: how to deliver material that is already
packaged (HLS + download files) on Backblaze B2 to the platform. It runs next to
the AWS import (`asset.delivered`), which is unchanged.

The platform copies nothing. It reads a package JSON from B2, checks that the
files exist, and creates (or updates) an asset that points at the files where
they are. Producers no longer write to the platform database.

## 1. Upload to B2

One package is one folder in the B2 bucket:

```
<FOLDER>/
  package.json            any name; uploaded last
  cmaf/index.m3u8         HLS master (one per stream)
  cmaf/...                variant playlists, init segments, segments
  cmaf-shorts/index.m3u8  more streams if needed
  mux/<name>.mp4          download files
  subs/<lang>.vtt         subtitles (optional)
  chapters.json           chapters (optional)
```

- **Folder name:** use `<SAFE_TITLE>-<uuid>` (the AWS ingest's form: upper case,
  `[0-9A-Z_.]`, then `-` and a UUID). The folder becomes the asset's
  `main_storage_path`, and a folder is one asset (see §5).
- **Characters:** stream paths, folder included, may only use
  `A-Z a-z 0-9 . _ / -`. Dots inside names (`WAIT...`) are fine; a `..` path
  segment is not.
- **HLS only:** `hls_cmaf` (fMP4/CMAF) or `hls_ts`. The master playlist must be
  named **`index.m3u8`**.
- **Everything of a stream under its master's folder.** Variants, segments,
  subtitles and I-frame playlists must sit in or below the folder of their
  `index.m3u8`, referenced with relative URIs. Playback authorizes exactly that
  folder; `../` siblings will not play.
- **Upload order:** all media first, the package JSON last, then send the event
  (§3). The platform checks that every file exists when the event arrives.
- Don't change or remove files of a delivered package; deliver again instead
  (§5).

## 2. Package JSON

It follows today's ingest JSON (`asset.delivered`), with `streams` instead of
`smil_file`. All paths are relative to the JSON's folder.

```json
{
  "id": "VX-123456",
  "title": "My title",
  "duration": "00:42:10:00",
  "source": "mediabanken",
  "primary_media_type": "video",
  "chapters_file": "chapters.json",
  "streams": [
    {
      "path": "cmaf/index.m3u8",
      "type": "hls_cmaf",
      "configuration": "cmaf",
      "audiolanguages": ["no", "en", "de"],
      "subtitlelanguages": ["no", "en"]
    }
  ],
  "files": [
    {
      "path": "mux/MY_TITLE_no_1080.mp4",
      "mime": "video/mp4",
      "audiolanguage": "no",
      "subtitlelanguage": "",
      "resolution": "1920x1080"
    }
  ],
  "subtitles": {
    "no": "subs/no.vtt",
    "en": "subs/en.vtt"
  }
}
```

| Field | Required | Notes |
|---|---|---|
| `id` | no | Mediabanken / VX id. |
| `title` | yes | Asset name. |
| `duration` | yes | `HH:MM:SS:FF` (frames ignored); must be > 0. |
| `source` | no | Free text, as today. |
| `primary_media_type` | no | `video` or `audio`; omitted means video. |
| `chapters_file` | no | Chapters JSON, same format as today (see below). |
| `streams[]` | yes, ≥ 1 | One entry per HLS master. |
| `streams[].path` | yes | Path to `…/index.m3u8`. |
| `streams[].type` | no | `hls_cmaf` (default) or `hls_ts`. |
| `streams[].configuration` | no | Stored as the stream's configuration id, e.g. `cmaf`, `cmaf-shorts`. |
| `streams[].audiolanguages` | no | Audio languages in this stream. |
| `streams[].subtitlelanguages` | no | Subtitle languages in this stream. |
| `files[]` | no | Download files. |
| `files[].path`, `.mime` | yes | |
| `files[].audiolanguage`, `.subtitlelanguage`, `.resolution` | no | Empty string = none. |
| `subtitles` | no | `{ "<lang>": "<path>" }`. **Only checked for now** (the files must exist); a separate subtitle import will store them. |

File sizes are read from B2, so they are not in the JSON.

**Languages:** use the platform codes (ISO 639-1: `no`, `en`, `de`, `nl`, …).
Legacy codes are mapped like in the AWS import (`nor`/`nob`→`no`, `eng`→`en`,
`deu`/`ger`→`de`, `dan`→`da`, `fra`→`fr`, `swe`→`sv`, …). `et` and `ml` are stored as `est`
and `mal`, their codes in the `languages` table. A code the platform doesn't
know rejects the package.

**Chapters JSON** (unchanged from today): a list of

```json
{ "content_type": "song", "timestamp": 120.0, "title": "...", "label": "...",
  "description": "...", "highlight": false, "persons": ["..."],
  "song_collection": "HV", "song_number": "123" }
```

`content_type` is one of `speech`, `song`, `testimony`, `sing_along`, `theme`,
`interview`, `other`. Timestamps are seconds, between 0 and the duration.

## 3. Notify the platform

Publish one message to the Pub/Sub topic **`background_worker`** in the
environment's GCP project (the topic that already carries `asset.delivered`).
The message data is a JSON **CloudEvent**:

```json
{
  "specversion": "1.0",
  "id": "<unique id, e.g. a UUID>",
  "source": "mediabanken",
  "type": "asset.b2.delivered",
  "datacontenttype": "application/json",
  "data": { "jsonMetaPath": "<FOLDER>/package.json" }
}
```

`jsonMetaPath` is the key in the B2 bucket, without the bucket name and without
a leading slash. A new `id` per delivery.

Go, as `backend/cmd/pubsub-helper` does for `asset.delivered`:

```go
e := cloudevents.NewEvent()
e.SetID(uuid.NewString())
e.SetSource("mediabanken")
e.SetType("asset.b2.delivered")
_ = e.SetData(cloudevents.ApplicationJSON, map[string]string{"jsonMetaPath": key})
data, _ := json.Marshal(e)
_, err := topic.Publish(ctx, &pubsub.Message{Data: data}).Get(ctx)
```

gcloud:

```sh
gcloud pubsub topics publish background_worker --project <project> --message \
  '{"specversion":"1.0","id":"'"$(uuidgen)"'","source":"mediabanken","type":"asset.b2.delivered","datacontenttype":"application/json","data":{"jsonMetaPath":"MY_TITLE-1234/package.json"}}'
```

**Access (to set up):** today only the API and Directus service accounts may
publish to `background_worker`. The service account of re-packer / bccm-flows
must be added to the topic policy in `infra/background-jobs.tf`.

## 4. What the platform does

1. Reads the JSON from B2 and validates it (§2).
2. Checks that every stream master, file, subtitle and the chapters file
   exist in B2.
3. In one transaction:
   - creates the asset: encoding `bccm-b2-v1`, status **published**, not yet
     linked to any episode or media item (linking is done in Directus, as
     today);
   - creates its streams (served through the stream-proxy from the B2 CDN)
     with their languages, and its download files;
   - if there is a `chapters_file`, sets this asset's chapters. Other assets
     with the same VX id are not touched.

Nothing is written unless all of this succeeds.

## 5. Delivering again (updates)

Send the event again for the **same folder** to update its asset, e.g. after
adding an audio language or a download file:

- Title, duration, id, source and media type follow the JSON.
- Streams and files are matched by path: new ones are added, missing ones are
  removed, changed languages / mime / resolution / size are updated.
  A removed stream or file disappears from the apps immediately.
- The asset's status is kept: an asset an editor unpublished stays unpublished.
- If the JSON has a `chapters_file`, this asset's chapters are replaced.
- If nothing changed, nothing is written.

A new folder is a new asset. Two deliveries of one folder at the same time are
handled one after the other.

## 6. Errors and retries

- **Package errors** (invalid JSON, missing file, unknown language, bad path,
  non-HLS stream) are logged in the jobs service and **not retried**. Fix the
  package and send the event again.
- **Transient errors** (B2 or database unavailable) are retried by Pub/Sub with
  backoff (10 s … 10 min).

## 7. Relinking

An imported asset is not linked to anything. For assets re-packer made from a
MediaPackage asset (same `main_storage_path`), the `assets.relink` event moves
the links of episodes and media items, and the chapters, to the B2 asset:

```sh
gcloud pubsub topics publish background_worker --project <project> --message \
  '{"specversion":"1.0","id":"'"$(uuidgen)"'","source":"manual","type":"assets.relink","datacontenttype":"application/json","data":{"dryRun":true,"maxDuration":59}}'
```

Or from your own machine, against the database in `DB_CONNECTION_STRING` (a dry
run without `-relink`):

```sh
cd backend && go run ./cmd/assets-relink -max-duration 59
```

| Field | Default | |
|---|---|---|
| `dryRun` | `true` | Only log what would happen. |
| `limit` | 200 (dry run: all) | Assets per run. |
| `assetIds` | all | Only these assets (old or new id). |
| `minDuration`, `maxDuration` | none | Seconds, inclusive. `"maxDuration": 59` selects shorts. |
| `revert` | `false` | Link back to the MediaPackage asset. |

An asset is skipped, with the reason in the log, if the new one differs in
duration, lacks a language, has fewer download files or is ambiguous. The old
asset is unused afterwards and **the cleanup (§8) may delete it right away**,
after which `revert` is no longer possible.

## 8. Cleanup

Assets that no episode or media item uses for 30 days are deleted by the
unused-asset cleanup, together with their **whole folder in B2**. That job runs
as a dry run until it is switched on. Don't reuse or share a folder between
packages, and don't keep anything else in it.

Download files are also removed on their own, from storage and from the
platform, when every episode using the asset is unpublished (asset older than 2
months) or was published more than 2 months ago, unless it is downloadable for
public kids. Only files in `mux/` are touched; streams are not. Delivering such a
folder again needs the files uploaded again, or left out of `files`. This job is
also a dry run until it is switched on.

## For re-packer

- Keep packaging and uploading as now (`<main_storage_path>/<variant>/`,
  download files to `<main_storage_path>/mux/`).
- **Stop writing to the platform database** (assets, assetstreams, assetfiles).
  Instead write a package JSON (§2) into `<main_storage_path>/`, with one stream
  per variant (`"configuration": "cmaf"` or `"cmaf-shorts"`), the mux files
  under `files`, and `id`, `title`, `duration`, `source` and
  `primary_media_type` from the source asset. Then publish the event (§3).
- The new asset can be found by `main_storage_path = '<main_storage_path>'` and
  `encoding_version = 'bccm-b2-v1'` (for relink).
- `assetstreams.path` used to be written without a leading slash, which the API
  can't sign; the platform now builds the paths itself.

## For bccm-flows

- Instead of copying the SMIL, renditions and mux files to the S3 ingest
  bucket and sending `asset.delivered`, package to HLS (master `index.m3u8`),
  upload the package to B2 (§1), write the package JSON (§2) and send
  `asset.b2.delivered` (§3).
- The JSON keeps the fields you send today (`id`, `title`, `duration`,
  `source`, `primary_media_type`, `chapters_file`, `files[]`). `smil_file` is
  replaced by `streams[]` with explicit languages per stream, and `subtitles`
  is new.
- For chapter corrections, upload the chapters JSON to the jobs service’s
  B2 bucket (`B2_BUCKET`) at `timedmetadata/<VXID>/timedmetadata.json` before
  sending `asset.timedmetadata.delivered`. Keep the existing `vxID` and set
  `jsonPath` to that key. The event reads only B2 and updates all assets with
  that VX id long enough for the chapters. A missing key or invalid JSON is
  acknowledged, so resend the event after fixing the file.
- For regular `asset.delivered` imports, keep uploading the referenced
  `chapters.json` alongside the asset in the S3 ingest bucket.
