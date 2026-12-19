package sqlitestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/plugins/sqlite"
	"github.com/hehehai/AudioSmith/internal/core"
	"github.com/hehehai/AudioSmith/internal/store"
)

// takeRepo stores takes: the recipe as JSON (the source of truth, in the
// MVP's history.json shape) plus the columns queries filter on. The
// relation columns (voice, project) and starred win over the JSON when
// reading, since foreign keys may clear them.
type takeRepo struct {
	db  *sqlite.DB
	dir string
}

func (r *takeRepo) AudioDir() string { return r.dir }

func (r *takeRepo) AudioPath(t core.Take) string { return filepath.Join(r.dir, t.File) }

const takeUpsert = `INSERT INTO takes (id, created_at, file, text, model, voice_id, project_id, job_id, starred,
  sample_rate, audio_seconds, gen_seconds, origin, recipe)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  created_at = excluded.created_at, file = excluded.file, text = excluded.text, model = excluded.model,
  voice_id = excluded.voice_id, project_id = excluded.project_id, job_id = excluded.job_id,
  starred = excluded.starred, sample_rate = excluded.sample_rate, audio_seconds = excluded.audio_seconds,
  gen_seconds = excluded.gen_seconds, origin = excluded.origin, recipe = excluded.recipe`

// takeOrigin returns the indexed origin column value for t. Legacy music
// takes with Music metadata but empty Origin are indexed as TakeMusic so
// origin-indexed queries match them without scanning recipe JSON.
func takeOrigin(t core.Take) string {
	if t.Origin != "" {
		return t.Origin
	}
	if t.Music != nil {
		return core.TakeMusic
	}
	return ""
}

func takeStatement(t core.Take) (sqlite.Statement, error) {
	if err := validID(t.ID); err != nil {
		return sqlite.Statement{}, err
	}
	if t.File == "" || filepath.Base(t.File) != t.File {
		return sqlite.Statement{}, fmt.Errorf("take %s: file %q: %w", t.ID, t.File, core.ErrInvalid)
	}
	recipe, err := json.Marshal(t)
	if err != nil {
		return sqlite.Statement{}, err
	}
	return sqlite.Statement{SQL: takeUpsert, Args: []any{
		t.ID, t.CreatedAt.UnixMilli(), t.File, t.Text, t.Model, nullable(t.VoiceID), nullable(t.ProjectID),
		nullable(t.JobID), t.Starred, t.SampleRate, t.AudioSeconds, t.GenSeconds, takeOrigin(t), string(recipe),
	}}, nil
}

func (r *takeRepo) Put(ctx context.Context, t core.Take) error {
	st, err := takeStatement(t)
	if err != nil {
		return err
	}
	_, err = r.db.Execute(ctx, st.SQL, st.Args...)
	return wrap("take "+t.ID, err)
}

const takeColumns = `t.recipe, t.voice_id, t.project_id, t.starred`

func scanTake(row []any) (core.Take, error) {
	var t core.Take
	if err := json.Unmarshal(asBytes(row[0]), &t); err != nil {
		return t, err
	}
	t.VoiceID, t.ProjectID, t.Starred = asString(row[1]), asString(row[2]), asInt(row[3]) != 0
	return t, nil
}

func (r *takeRepo) Get(ctx context.Context, id string) (core.Take, error) {
	rows, err := r.db.Query(ctx, `SELECT `+takeColumns+` FROM takes t WHERE t.id = ?`, id)
	if err != nil {
		return core.Take{}, wrap("take "+id, err)
	}
	if len(rows.Values) == 0 {
		return core.Take{}, fmt.Errorf("take %s: %w", id, core.ErrNotFound)
	}
	return scanTake(rows.Values[0])
}

func takeWhere(q core.TakeQuery) (string, []any) {
	var where []string
	var args []any
	if s := strings.TrimSpace(q.Search); s != "" {
		if useFTS(s) {
			where = append(where, `t.seq IN (SELECT rowid FROM takes_fts WHERE takes_fts MATCH ?)`)
			args = append(args, ftsPhrase(s))
		} else {
			where = append(where, `t.text LIKE ? ESCAPE '\'`)
			args = append(args, likePattern(s))
		}
	}
	if q.Model != "" {
		where, args = append(where, `t.model = ?`), append(args, q.Model)
	}
	if q.Models != nil {
		models, _ := json.Marshal(q.Models)
		where, args = append(where, `t.model IN (SELECT value FROM json_each(?))`), append(args, string(models))
	}
	if q.MusicModels != nil {
		ids, _ := json.Marshal(q.MusicModels)
		where = append(where, `t.origin = ? AND COALESCE(json_extract(t.recipe, '$.music.modelId'), '') IN (SELECT value FROM json_each(?))`)
		args = append(args, core.TakeMusic, string(ids))
	}
	if q.StudioOnly {
		where = append(where, `t.project_id IS NULL AND t.origin IN ('', 'studio')`)
	}
	if q.VoiceID != "" {
		where, args = append(where, `t.voice_id = ?`), append(args, q.VoiceID)
	}
	if q.ProjectID != "" {
		where, args = append(where, `t.project_id = ?`), append(args, q.ProjectID)
	}
	if q.Origin != "" {
		where, args = append(where, `t.origin = ?`), append(args, q.Origin)
	}
	if q.ExcludeOrigin != "" {
		where, args = append(where, `t.origin != ?`), append(args, q.ExcludeOrigin)
	}
	if q.Starred {
		where = append(where, `t.starred = 1`)
	}
	if len(where) == 0 {
		return "", nil
	}
	return ` WHERE ` + strings.Join(where, ` AND `), args
}

// TakeMusicModel is a distinct (model repo, music.modelId) pair among music takes.
type TakeMusicModel struct {
	Model   string
	ModelID string
}

// TakeCount counts matching takes across all pages without reading recipes.
func (s *Store) TakeCount(ctx context.Context, q core.TakeQuery) (int, error) {
	return s.takes.Count(ctx, q)
}

// TakeModels enumerates distinct take models without reading scripts or recipes.
func (s *Store) TakeModels(ctx context.Context) ([]string, error) {
	return s.takes.Models(ctx)
}

// TakeMusicModels enumerates distinct (model, music.modelId) pairs for music takes
// using the origin index without scanning speech takes.
func (s *Store) TakeMusicModels(ctx context.Context) ([]TakeMusicModel, error) {
	rows, err := s.db.Query(ctx,
		`SELECT DISTINCT model, COALESCE(json_extract(recipe, '$.music.modelId'), '') FROM takes WHERE origin = ?`,
		core.TakeMusic)
	if err != nil {
		return nil, wrap("take music models", err)
	}
	out := make([]TakeMusicModel, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, TakeMusicModel{Model: asString(row[0]), ModelID: asString(row[1])})
	}
	return out, nil
}

func (r *takeRepo) Count(ctx context.Context, q core.TakeQuery) (int, error) {
	where, args := takeWhere(q)
	rows, err := r.db.Query(ctx, `SELECT count(*) FROM takes t`+where, args...)
	if err != nil {
		return 0, wrap("count takes", err)
	}
	if len(rows.Values) == 0 {
		return 0, nil
	}
	return int(asInt(rows.Values[0][0])), nil
}

func (r *takeRepo) Models(ctx context.Context) ([]string, error) {
	rows, err := r.db.Query(ctx, `SELECT DISTINCT model FROM takes`)
	if err != nil {
		return nil, wrap("take models", err)
	}
	out := make([]string, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, asString(row[0]))
	}
	return out, nil
}

func (r *takeRepo) Page(ctx context.Context, q core.TakeQuery) (store.TakePage, error) {
	items, err := r.List(ctx, q)
	if err != nil {
		return store.TakePage{}, err
	}
	if q.Limit <= 0 || (q.Offset <= 0 && len(items) < q.Limit) {
		return store.TakePage{Items: items, Total: len(items)}, nil
	}
	total, err := r.Count(ctx, q)
	if err != nil {
		return store.TakePage{}, err
	}
	return store.TakePage{Items: items, Total: total}, nil
}

func (r *takeRepo) List(ctx context.Context, q core.TakeQuery) ([]core.Take, error) {
	where, args := takeWhere(q)
	const order = ` ORDER BY t.created_at DESC, t.id DESC`
	sql := `SELECT ` + takeColumns + ` FROM takes t`
	if q.Limit > 0 {
		// Sort/skip only row IDs first so full recipes are fetched for the requested page alone.
		var ids string
		ids, args = page(`SELECT t.seq FROM takes t`+where+order, args, q.Limit, q.Offset)
		sql += ` WHERE t.seq IN (` + ids + `)` + order
	} else {
		sql, args = page(sql+where+order, args, q.Limit, q.Offset)
	}
	rows, err := r.db.Query(ctx, sql, args...)
	if err != nil {
		return nil, wrap("takes", err)
	}
	out := make([]core.Take, 0, len(rows.Values))
	for _, row := range rows.Values {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		t, err := scanTake(row)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// Prunable returns take IDs beyond keep, excluding starred and project takes
// before counting. Uses the takes_prunable index without reading recipes.
func (r *takeRepo) Prunable(ctx context.Context, keep int) ([]string, error) {
	if keep <= 0 {
		return nil, nil
	}
	rows, err := r.db.Query(ctx,
		`SELECT id FROM takes WHERE starred = 0 AND project_id IS NULL ORDER BY created_at DESC, id DESC LIMIT -1 OFFSET ?`, keep)
	if err != nil {
		return nil, wrap("prunable takes", err)
	}
	out := make([]string, 0, len(rows.Values))
	for _, row := range rows.Values {
		out = append(out, asString(row[0]))
	}
	return out, nil
}

// page adds LIMIT/OFFSET; limit 0 means no limit.
func page(sql string, args []any, limit, offset int) (string, []any) {
	if limit <= 0 && offset <= 0 {
		return sql, args
	}
	if limit <= 0 {
		limit = -1
	}
	return sql + ` LIMIT ? OFFSET ?`, append(args, limit, max(offset, 0))
}

// Delete removes the row, then the audio file (a missing file is fine).
func (r *takeRepo) Delete(ctx context.Context, id string) error {
	rows, err := r.db.Query(ctx, `DELETE FROM takes WHERE id = ? RETURNING file`, id)
	if err != nil {
		return wrap("take "+id, err)
	}
	if len(rows.Values) == 0 {
		return fmt.Errorf("take %s: %w", id, core.ErrNotFound)
	}
	file := asString(rows.Values[0][0])
	if file != "" && filepath.Base(file) == file {
		if err := os.Remove(filepath.Join(r.dir, file)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("take %s: removing audio: %w", id, err)
		}
	}
	return nil
}
