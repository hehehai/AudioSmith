-- AudioSmith database, migration 8: take origin index, prunable index, and
-- dub cover projection column.
--
-- * takes.origin: copied from recipe JSON (or 'music' when recipe.music is
--   present) so Library.Counts and Music.List use the index instead of
--   scanning and parsing every take's recipe JSON.
-- * takes_origin_created: speeds up Music.List and origin-filtered queries,
--   and gives Library.Counts a covering index on takes.origin.
-- * takes_prunable: partial index for Takes.Prune ID selection without
--   reading recipes or starred/project takes.
-- * dubs.cover_path: relative poster/thumbnail file name inside the dub's
--   directory, eliminating N+1 full-document reads on the Dub list page.

ALTER TABLE takes ADD COLUMN origin TEXT NOT NULL DEFAULT '';
UPDATE takes SET origin = CASE
  WHEN json_valid(recipe) AND json_type(recipe) = 'object' THEN
    CASE
      WHEN COALESCE(CAST(json_extract(recipe, '$.origin') AS TEXT), '') != '' THEN CAST(json_extract(recipe, '$.origin') AS TEXT)
      WHEN json_extract(recipe, '$.music') IS NOT NULL THEN 'music'
      ELSE ''
    END
  ELSE ''
END;
CREATE INDEX takes_origin_created ON takes(origin, created_at DESC, id DESC);
CREATE INDEX takes_prunable ON takes(created_at DESC, id DESC) WHERE starred = 0 AND project_id IS NULL;

ALTER TABLE dubs ADD COLUMN cover_path TEXT NOT NULL DEFAULT '';
UPDATE dubs SET cover_path = CASE
  WHEN json_valid(doc) AND json_type(doc) = 'object' THEN
    COALESCE(
      NULLIF(CAST(json_extract(doc, '$.media.poster') AS TEXT), ''),
      NULLIF(CAST(json_extract(doc, '$.source.meta.thumbnail') AS TEXT), ''),
      ''
    )
  ELSE ''
END;
