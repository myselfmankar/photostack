-- +goose Up

-- One row per photo or video: file facts, EXIF and location live together,
-- because each file has exactly one of each.
CREATE TABLE images (
    id             bigserial PRIMARY KEY,
    filename       text NOT NULL UNIQUE,          -- the file is <uploads>/<filename>
    upload_date    timestamp NOT NULL DEFAULT LOCALTIMESTAMP,
    status         text NOT NULL DEFAULT 'processing', -- processing | completed | failed
    media_type     text NOT NULL DEFAULT 'photo', -- photo | video
    is_favorite    boolean NOT NULL DEFAULT false,

    width          integer,
    height         integer,
    image_size     bigint,                        -- bytes
    duration       double precision,              -- seconds, videos only
    fingerprint    text,                          -- dHash, for near-duplicates
    sha256         text,                          -- exact duplicates
    edited_with    text,                          -- editing software named in EXIF
    trailing_bytes bigint,                        -- data after the image's end marker

    date_taken     timestamp,
    camera_model   text,
    lens_model     text,
    f_number       double precision,
    exposure_time  text,
    iso            integer,
    focal_length   text,

    latitude       double precision,
    longitude      double precision,
    address        text                           -- looked up later by geocoding
);
CREATE INDEX images_status_idx ON images (status);
CREATE INDEX images_fingerprint_idx ON images (fingerprint);
CREATE INDEX images_sha256_idx ON images (sha256);
CREATE INDEX images_date_taken_idx ON images (date_taken);

CREATE TABLE tags (
    id   bigserial PRIMARY KEY,
    name text NOT NULL UNIQUE
);

CREATE TABLE image_tags (
    image_id bigint NOT NULL REFERENCES images (id) ON DELETE CASCADE,
    tag_id   bigint NOT NULL REFERENCES tags (id) ON DELETE CASCADE,
    PRIMARY KEY (image_id, tag_id)
);

CREATE TABLE albums (
    id          bigserial PRIMARY KEY,
    name        text NOT NULL,
    description text,
    created_at  timestamp NOT NULL DEFAULT LOCALTIMESTAMP
);

CREATE TABLE album_images (
    album_id bigint NOT NULL REFERENCES albums (id) ON DELETE CASCADE,
    image_id bigint NOT NULL REFERENCES images (id) ON DELETE CASCADE,
    PRIMARY KEY (album_id, image_id)
);

-- +goose Down
DROP TABLE album_images;
DROP TABLE albums;
DROP TABLE image_tags;
DROP TABLE tags;
DROP TABLE images;
