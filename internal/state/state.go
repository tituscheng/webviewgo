// Package state persists window geometry in a profile SQLite database.
package state

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/tituscheng/webviewgo/internal/types"
)

const schema = `
CREATE TABLE IF NOT EXISTS window_state (
	id INTEGER PRIMARY KEY CHECK (id = 1),
	x INTEGER NOT NULL,
	y INTEGER NOT NULL,
	width INTEGER NOT NULL,
	height INTEGER NOT NULL,
	fullscreen INTEGER NOT NULL,
	zoom REAL NOT NULL,
	devtools INTEGER NOT NULL
);`

// Migrate creates the window_state table when it is missing.
func Migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("state: migrate: %w", err)
	}
	return nil
}

// Load reads the saved window. ok is false when no row has been written.
func Load(ctx context.Context, db *sql.DB) (types.WindowState, bool, error) {
	var st types.WindowState
	var fullscreen, devtools int
	err := db.QueryRowContext(ctx, `
		SELECT x, y, width, height, fullscreen, zoom, devtools
		FROM window_state WHERE id = 1`).Scan(
		&st.X, &st.Y, &st.Width, &st.Height, &fullscreen, &st.Zoom, &devtools,
	)
	if err == sql.ErrNoRows {
		return types.WindowState{}, false, nil
	}
	if err != nil {
		return types.WindowState{}, false, fmt.Errorf("state: load: %w", err)
	}
	st.Fullscreen = fullscreen != 0
	st.DevTools = devtools != 0
	return st, true, nil
}

// Save upserts the single window row.
func Save(ctx context.Context, db *sql.DB, st types.WindowState) error {
	fullscreen := 0
	if st.Fullscreen {
		fullscreen = 1
	}
	devtools := 0
	if st.DevTools {
		devtools = 1
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO window_state (id, x, y, width, height, fullscreen, zoom, devtools)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			x = excluded.x,
			y = excluded.y,
			width = excluded.width,
			height = excluded.height,
			fullscreen = excluded.fullscreen,
			zoom = excluded.zoom,
			devtools = excluded.devtools
	`, st.X, st.Y, st.Width, st.Height, fullscreen, st.Zoom, devtools)
	if err != nil {
		return fmt.Errorf("state: save: %w", err)
	}
	return nil
}
