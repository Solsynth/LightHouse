// Command backfill-references seeds the file reference ledger
// (file_references) from the file snapshots consumer services already store.
// It is a one-time migration: run it once after deploying a filesystem build
// that includes the ledger and after the consumer services' databases exist.
// Re-running it is safe; existing references are left alone (ON CONFLICT DO
// NOTHING).
//
// Usage:
//
//	backfill-references -filesystem-dsn "$FILESYSTEM_DSN" \
//	  -source stargate="$STARGATE_DSN" \
//	  -source sphere="$SPHERE_DSN" \
//	  -source messager="$MESSAGER_DSN" \
//	  -source elecpostal="$ELECPOSTAL_DSN" \
//	  -source express="$EXPRESS_DSN" \
//	  -source ideask="$IDEASK_DSN" \
//	  -source valve="$VALVE_DSN" \
//	  -source persona="$PERSONA_DSN" \
//	  [-dry-run]
//
// Each -source names one consumer service and its database DSN; only the
// sources passed are scanned. References whose file id no longer exists in
// the filesystem database are skipped and reported. -dry-run still reads the
// filesystem database (to report missing files) but writes nothing.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"src.solsynth.dev/sosys/filesystem/database"
)

// extractQuery selects (resource_id, file_id) pairs for one situation.
type extractQuery struct {
	Situation string
	SQL       string
}

// source describes one consumer service: the ledger service name it writes
// under and the queries that recover its current usages.
type source struct {
	Service string
	Queries []extractQuery
}

func jsonbIDs(column string) string {
	return fmt.Sprintf(`SELECT elem->>'id' FROM jsonb_array_elements(CASE WHEN jsonb_typeof((%s)::jsonb) = 'array' THEN (%s)::jsonb ELSE '[]'::jsonb END) elem`, column, column)
}

func jsonbID(column string) string {
	return fmt.Sprintf(`CASE WHEN jsonb_typeof((%s)::jsonb) = 'object' THEN (%s)::jsonb->>'id' ELSE '' END`, column, column)
}

func jsonbTextIDs(column string) string {
	return fmt.Sprintf(`SELECT value FROM jsonb_array_elements_text(CASE WHEN jsonb_typeof((%s)::jsonb) = 'array' THEN (%s)::jsonb ELSE '[]'::jsonb END) value`, column, column)
}

// sourceRegistry maps a -source name to the extraction queries for that
// consumer. Table and column names match the services' GORM entities; keep
// the situation strings in step with the services' filerefs call sites.
func sourceRegistry(name string) (source, bool) {
	switch name {
	case "stargate":
		return source{Service: "stargate", Queries: []extractQuery{
			{"profile.picture", fmt.Sprintf(`SELECT account_id::text, %s FROM account_profiles WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"profile.background", fmt.Sprintf(`SELECT account_id::text, %s FROM account_profiles WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"status.icon", fmt.Sprintf(`SELECT id::text, %s FROM account_statuses WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"status.background", fmt.Sprintf(`SELECT id::text, %s FROM account_statuses WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"realm.picture", fmt.Sprintf(`SELECT id::text, %s FROM realms WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"realm.background", fmt.Sprintf(`SELECT id::text, %s FROM realms WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"calendar_event.icon", fmt.Sprintf(`SELECT id::text, %s FROM user_calendar_events WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"calendar_event.background", fmt.Sprintf(`SELECT id::text, %s FROM user_calendar_events WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			// Ticket attachments live on ticket messages; tickets.resources is
			// free-form link strings, not file references.
			{"ticket_message.file", fmt.Sprintf(`SELECT id::text, f FROM ticket_messages, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("files"))},
		}}, true
	case "sphere":
		return source{Service: "sphere", Queries: []extractQuery{
			{"post.attachment", fmt.Sprintf(`SELECT id::text, f FROM posts, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
			{"post_collection.icon", fmt.Sprintf(`SELECT id::text, %s FROM post_collections WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"post_collection.background", fmt.Sprintf(`SELECT id::text, %s FROM post_collections WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"publisher.picture", fmt.Sprintf(`SELECT id::text, %s FROM publishers WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"publisher.background", fmt.Sprintf(`SELECT id::text, %s FROM publishers WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"sticker.image", fmt.Sprintf(`SELECT id::text, %s FROM stickers WHERE %s <> ''`, jsonbID("image"), jsonbID("image"))},
			{"sticker_pack.icon", fmt.Sprintf(`SELECT id::text, %s FROM sticker_packs WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"survey.attachment", fmt.Sprintf(`SELECT id::text, f FROM surveys, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
			{"survey_question.attachment", fmt.Sprintf(`SELECT id::text, f FROM survey_questions, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
			{"livestream.thumbnail", fmt.Sprintf(`SELECT id::text, %s FROM live_streams WHERE %s <> ''`, jsonbID("thumbnail"), jsonbID("thumbnail"))},
		}}, true
	case "messager":
		return source{Service: "messager", Queries: []extractQuery{
			{"message.attachment", fmt.Sprintf(`SELECT id::text, f FROM chat_messages, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
			{"message.attachment", fmt.Sprintf(`SELECT id::text, f FROM chat_messages, LATERAL (%s) u(f) WHERE f <> ''`, jsonbTextIDs("meta->'attachments_id'"))},
			{"room.picture", fmt.Sprintf(`SELECT id::text, %s FROM chat_rooms WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"room.background", fmt.Sprintf(`SELECT id::text, %s FROM chat_rooms WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
		}}, true
	case "elecpostal":
		return source{Service: "elecpostal", Queries: []extractQuery{
			{"attachment.file", `SELECT fid, fid FROM (SELECT COALESCE(NULLIF(storage_key, ''), file->>'id') AS fid FROM attachments) t WHERE COALESCE(fid, '') <> ''`},
		}}, true
	case "express":
		return source{Service: "express", Queries: []extractQuery{
			{"custom_app.picture", fmt.Sprintf(`SELECT id, %s FROM custom_apps WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"custom_app.background", fmt.Sprintf(`SELECT id, %s FROM custom_apps WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"app_product.picture", fmt.Sprintf(`SELECT id, %s FROM app_products WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"app_product.background", fmt.Sprintf(`SELECT id, %s FROM app_products WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"product.icon", fmt.Sprintf(`SELECT id, %s FROM products WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"product.background", fmt.Sprintf(`SELECT id, %s FROM products WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
			{"product.preview", fmt.Sprintf(`SELECT id, f FROM products, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("previews"))},
			{"product.preview", fmt.Sprintf(`SELECT id, f FROM products, LATERAL (SELECT elem->>'id' AS f FROM jsonb_array_elements(CASE WHEN jsonb_typeof((preview_groups)::jsonb) = 'array' THEN (preview_groups)::jsonb ELSE '[]'::jsonb END) grp, jsonb_array_elements(CASE WHEN jsonb_typeof(grp->'previews') = 'array' THEN grp->'previews' ELSE '[]'::jsonb END) elem) u WHERE f <> ''`)},
			{"release.attachment", fmt.Sprintf(`SELECT id, f FROM releases, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
			{"product_review.author_picture", fmt.Sprintf(`SELECT id, %s FROM product_reviews WHERE %s <> ''`, jsonbID("author_picture"), jsonbID("author_picture"))},
		}}, true
	case "ideask":
		return source{Service: "ideask", Queries: []extractQuery{
			{"folder.icon", fmt.Sprintf(`SELECT id, %s FROM folders WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"folder.cover", fmt.Sprintf(`SELECT id, %s FROM folders WHERE %s <> ''`, jsonbID("cover"), jsonbID("cover"))},
			{"page.icon", fmt.Sprintf(`SELECT id, %s FROM pages WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"page.cover", fmt.Sprintf(`SELECT id, %s FROM pages WHERE %s <> ''`, jsonbID("cover"), jsonbID("cover"))},
			{"collection.icon", fmt.Sprintf(`SELECT id, %s FROM collections WHERE %s <> ''`, jsonbID("icon"), jsonbID("icon"))},
			{"task.attachment", fmt.Sprintf(`SELECT id, f FROM tasks, LATERAL (%s) u(f) WHERE f <> ''`, jsonbIDs("attachments"))},
		}}, true
	case "valve":
		return source{Service: "valve", Queries: []extractQuery{
			{"workspace.picture", fmt.Sprintf(`SELECT id::text, %s FROM workspaces WHERE %s <> ''`, jsonbID("picture"), jsonbID("picture"))},
			{"workspace.background", fmt.Sprintf(`SELECT id::text, %s FROM workspaces WHERE %s <> ''`, jsonbID("background"), jsonbID("background"))},
		}}, true
	case "persona":
		return source{Service: "persona", Queries: []extractQuery{
			{"knowledge.source.file", `SELECT source_id, drive_file_id FROM kb_source_versions WHERE COALESCE(drive_file_id, '') <> ''`},
			{"knowledge.artifact.file", `SELECT id, drive_file_id FROM kb_artifacts WHERE COALESCE(drive_file_id, '') <> ''`},
			{"conversation.attachment", fmt.Sprintf(`SELECT id, f FROM conversation_messages, LATERAL (%s) u(f) WHERE f <> ''`, jsonbTextIDs("metadata->'attachment_ids'"))},
			{"conversation.attachment", `SELECT id, part->>'attachment_id' FROM conversation_messages, LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof((metadata)::jsonb->'input_parts') = 'array' THEN (metadata)::jsonb->'input_parts' ELSE '[]'::jsonb END) part WHERE COALESCE(part->>'attachment_id', '') <> ''`},
		}}, true
	}
	return source{}, false
}

// sourceFlags collects repeated -source name=dsn flags.
type sourceFlags struct {
	names []string
	dsns  map[string]string
}

func (s *sourceFlags) String() string { return fmt.Sprintf("%v", s.dsns) }

func (s *sourceFlags) Set(value string) error {
	name, dsn, ok := strings.Cut(value, "=")
	if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(dsn) == "" {
		return fmt.Errorf("expected name=dsn, got %q", value)
	}
	if s.dsns == nil {
		s.dsns = map[string]string{}
	}
	name = strings.TrimSpace(name)
	if _, exists := s.dsns[name]; !exists {
		s.names = append(s.names, name)
	}
	s.dsns[name] = strings.TrimSpace(dsn)
	return nil
}

type stats struct {
	scanned int
	missing int
	skipped int
	created int
}

func main() {
	var (
		filesystemDSN string
		dryRun        bool
		batchSize     int
	)
	var sources sourceFlags
	flag.StringVar(&filesystemDSN, "filesystem-dsn", "", "PostgreSQL DSN of the filesystem database (required)")
	flag.Var(&sources, "source", "consumer database to backfill as name=dsn (repeatable: stargate, sphere, messager, elecpostal, express, ideask, valve, persona)")
	flag.BoolVar(&dryRun, "dry-run", false, "scan and report without writing file_references")
	flag.IntVar(&batchSize, "batch", 500, "rows per insert batch")
	flag.Parse()

	if strings.TrimSpace(filesystemDSN) == "" || len(sources.names) == 0 {
		flag.Usage()
		os.Exit(2)
	}

	fsDB, err := gorm.Open(postgres.Open(filesystemDSN), &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
	if err != nil {
		fail("open filesystem database: %v", err)
	}
	if !fsDB.Migrator().HasTable(&database.FileReference{}) {
		fail("filesystem database has no file_references table; deploy the filesystem service once before backfilling")
	}

	sort.Strings(sources.names)
	totalCreated := 0
	for _, name := range sources.names {
		src, ok := sourceRegistry(name)
		if !ok {
			fail("unknown source %q", name)
		}
		consumerDB, err := gorm.Open(postgres.Open(sources.dsns[name]), &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
		if err != nil {
			fail("open %s database: %v", name, err)
		}
		for _, query := range src.Queries {
			st, err := backfillQuery(fsDB, consumerDB, src.Service, query, batchSize, dryRun)
			if err != nil {
				fail("%s %s: %v", src.Service, query.Situation, err)
			}
			totalCreated += st.created
			fmt.Printf("%-12s %-28s scanned=%-7d created=%-7d existing=%-7d missing_file=%-7d\n",
				src.Service, query.Situation, st.scanned, st.created, st.skipped, st.missing)
		}
		sqlDB, _ := consumerDB.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	}
	mode := ""
	if dryRun {
		mode = " (dry-run, nothing written)"
	}
	fmt.Printf("total created=%d%s\n", totalCreated, mode)
}

func backfillQuery(fsDB, consumerDB *gorm.DB, service string, query extractQuery, batchSize int, dryRun bool) (stats, error) {
	var st stats
	rows, err := consumerDB.Raw(query.SQL).Rows()
	if err != nil {
		return st, fmt.Errorf("extract: %w", err)
	}
	defer rows.Close()

	type pending struct {
		fileID     string
		resourceID string
	}
	var batch []pending
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		fileIDs := make([]string, 0, len(batch))
		for _, row := range batch {
			fileIDs = append(fileIDs, row.fileID)
		}
		var existing []string
		if err := fsDB.Raw("SELECT id FROM cloud_files WHERE id IN ?", fileIDs).Scan(&existing).Error; err != nil {
			return fmt.Errorf("check files: %w", err)
		}
		exists := make(map[string]bool, len(existing))
		for _, id := range existing {
			exists[id] = true
		}
		refs := make([]database.FileReference, 0, len(batch))
		for _, row := range batch {
			if !exists[row.fileID] {
				st.missing++
				continue
			}
			refs = append(refs, database.FileReference{
				FileID:     row.fileID,
				Service:    service,
				Situation:  query.Situation,
				ResourceID: row.resourceID,
			})
		}
		batch = batch[:0]
		if len(refs) == 0 {
			return nil
		}
		if dryRun {
			st.created += len(refs)
			return nil
		}
		result := fsDB.Clauses(clause.OnConflict{DoNothing: true}).Create(&refs)
		if result.Error != nil {
			return fmt.Errorf("insert references: %w", result.Error)
		}
		st.created += int(result.RowsAffected)
		st.skipped += len(refs) - int(result.RowsAffected)
		return nil
	}

	for rows.Next() {
		var resourceID, fileID *string
		if err := rows.Scan(&resourceID, &fileID); err != nil {
			return st, fmt.Errorf("scan row: %w", err)
		}
		st.scanned++
		if resourceID == nil || fileID == nil {
			continue
		}
		res := strings.TrimSpace(*resourceID)
		file := strings.TrimSpace(*fileID)
		if res == "" || file == "" {
			continue
		}
		batch = append(batch, pending{fileID: file, resourceID: res})
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return st, err
			}
		}
	}
	if err := rows.Err(); err != nil {
		return st, err
	}
	if err := flush(); err != nil {
		return st, err
	}
	return st, nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "backfill-references: "+format+"\n", args...)
	os.Exit(1)
}
