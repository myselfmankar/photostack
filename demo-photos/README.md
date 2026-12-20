# Demo photos

The current set (31 photos + 1 duplicate, 8 cities) comes from Wikimedia Commons.
Credits: [ATTRIBUTION.md](ATTRIBUTION.md).

**Sample dates.** To show "On this day" in the demo, the EXIF date of three photos
was changed to December 20 in different years (time of day, camera and GPS
unchanged). They aren't the real capture dates:

| File | Original date | Demo date |
|---|---|---|
| `lisbon-1.jpg` | 2015-03-31 | 2022-12-20 |
| `amsterdam-1.jpg` | 2017-04-02 | 2023-12-20 |
| `varanasi-1.jpg` | 2015-11-04 | 2024-12-20 |

Photos in this folder are copied into the Docker image and indexed when the
container starts. Used for the public demo (`DEMO_MODE=true`).

**Choosing photos**

- Use photos you have the rights to publish: your own, or freely licensed ones
  (Unsplash, Pexels, Wikimedia Commons; check each license).
- **GPS is public.** Every photo with location data shows up on the map with
  its exact coordinates. Don't use photos taken at home or anywhere private.
- For a good demo, include:
  - 20–40 photos across a few months and 2–3 trips (fills the timeline and month albums)
  - photos with GPS in a few cities (fills the map)
  - one or two exact or resized copies (shows Duplicates)
  - a couple of portrait (tall) photos (shows the shape-preserving grid)
- JPG, PNG or HEIC. Keep the total under ~100 MB so the image stays small.
