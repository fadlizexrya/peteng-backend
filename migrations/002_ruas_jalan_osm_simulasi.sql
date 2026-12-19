-- Menyiapkan kolom/index penghubung ruas_jalan dengan data OSM.
ALTER TABLE public.ruas_jalan
    ADD COLUMN IF NOT EXISTS osm_id integer;

CREATE UNIQUE INDEX IF NOT EXISTS idx_ruas_jalan_osm_id
    ON public.ruas_jalan (osm_id)
    WHERE osm_id IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_ruas_jalan_geom_32749
    ON public.ruas_jalan USING gist (ST_Transform(geom, 32749));

-- Mengisi ruas_jalan dari seluruh jaringan jalan OSM yang relevan.
-- Sebaran status simulasi: 50% terang, 30% redup, 20% gelap.
WITH osm_relevan AS (
    SELECT
        o.id,
        o.name,
        ST_Force2D(
            CASE
                WHEN GeometryType(ST_LineMerge(o.geom)) = 'LINESTRING'
                    THEN ST_LineMerge(o.geom)
                ELSE ST_GeometryN(o.geom, 1)
            END
        ) AS geom
    FROM public.ruas_jalan_osm o
    WHERE o.geom IS NOT NULL
      AND o.highway IN (
          'residential', 'unclassified', 'service', 'living_street', 'track',
          'tertiary', 'secondary', 'primary', 'trunk', 'motorway',
          'tertiary_link', 'secondary_link', 'primary_link', 'trunk_link',
          'motorway_link'
      )
)
INSERT INTO public.ruas_jalan (
    osm_id,
    nama_ruas,
    geom,
    tingkat_penerangan,
    sumber_data,
    updated_at
)
SELECT
    s.id,
    COALESCE(NULLIF(BTRIM(s.name), ''), 'Ruas OSM ' || s.id),
    s.geom,
    CASE
        WHEN (s.id * 37) % 10 < 5 THEN 'terang'
        WHEN (s.id * 37) % 10 < 8 THEN 'redup'
        ELSE 'gelap'
    END,
    'simulasi_pengujian',
    NOW()
FROM osm_relevan s
ON CONFLICT (osm_id) WHERE osm_id IS NOT NULL DO NOTHING;

-- Menjaga konsistensi sebaran status untuk baris simulasi yang sudah ada.
UPDATE public.ruas_jalan
SET tingkat_penerangan = CASE
        WHEN (osm_id * 37) % 10 < 5 THEN 'terang'
        WHEN (osm_id * 37) % 10 < 8 THEN 'redup'
        ELSE 'gelap'
    END,
    updated_at = NOW()
WHERE sumber_data = 'simulasi_pengujian'
  AND osm_id IS NOT NULL;
