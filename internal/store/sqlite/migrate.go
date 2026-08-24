package sqlite

import (
	"context"
	"database/sql"
	"fmt"
)

// schemaVersion 为当前 schema 版本号，新增迁移时递增并在 migrations 中登记。
const schemaVersion = 1

// migrations 为按版本顺序执行的 DDL 脚本，全部幂等。
var migrations = map[int][]string{
	1: {
		`CREATE TABLE IF NOT EXISTS lines(
			id TEXT PRIMARY KEY,
			code TEXT NOT NULL UNIQUE,
			name TEXT NOT NULL,
			region TEXT NOT NULL,
			status TEXT NOT NULL,
			recheck_required INTEGER NOT NULL DEFAULT 0,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS sections(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			seq INTEGER NOT NULL,
			tower_from TEXT NOT NULL,
			tower_to TEXT NOT NULL,
			length_m REAL NOT NULL,
			base_risk INTEGER NOT NULL DEFAULT 1,
			status TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(line_id, seq)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_sections_line ON sections(line_id, seq)`,
		`CREATE TABLE IF NOT EXISTS stations(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			kind TEXT NOT NULL,
			name TEXT NOT NULL,
			device_status TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_stations_line ON stations(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS rule_versions(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			version_no INTEGER NOT NULL,
			wind_warn_ms REAL NOT NULL,
			wind_stop_ms REAL NOT NULL,
			visibility_warn_m REAL NOT NULL,
			visibility_stop_m REAL NOT NULL,
			snowfall_warn_cm REAL NOT NULL,
			snowfall_stop_cm REAL NOT NULL,
			max_load_pct REAL NOT NULL,
			status TEXT NOT NULL,
			enabled_at TEXT,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE(line_id, version_no)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_rules_line ON rule_versions(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS observations(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			observed_at TEXT NOT NULL,
			received_at TEXT NOT NULL,
			wind_ms REAL NOT NULL,
			visibility_m REAL NOT NULL,
			snowfall_cm REAL NOT NULL,
			temp_c REAL NOT NULL,
			late INTEGER NOT NULL DEFAULT 0,
			seq INTEGER NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_obs_line_time ON observations(line_id, observed_at)`,
		`CREATE INDEX IF NOT EXISTS idx_obs_line_id ON observations(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS windows(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			planned_start TEXT NOT NULL,
			planned_end TEXT NOT NULL,
			status TEXT NOT NULL,
			snapshot TEXT NOT NULL,
			close_reason TEXT NOT NULL DEFAULT '',
			opened_at TEXT,
			closed_at TEXT,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_windows_line ON windows(line_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_windows_status ON windows(status, planned_end)`,
		`CREATE TABLE IF NOT EXISTS shutdown_commands(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			idempotency_key TEXT NOT NULL UNIQUE,
			reason TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS lockouts(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			command_id TEXT NOT NULL REFERENCES shutdown_commands(id),
			active INTEGER NOT NULL DEFAULT 1,
			released_at TEXT,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_lockouts_line ON lockouts(line_id, active)`,
		`CREATE TABLE IF NOT EXISTS work_orders(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			lockout_id TEXT NOT NULL DEFAULT '',
			title TEXT NOT NULL,
			section_ids TEXT NOT NULL,
			crew TEXT NOT NULL,
			status TEXT NOT NULL,
			deadline_at TEXT NOT NULL,
			started_at TEXT,
			finished_at TEXT,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_orders_line ON work_orders(line_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_orders_status ON work_orders(status, deadline_at)`,
		`CREATE TABLE IF NOT EXISTS inspection_rounds(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			kind TEXT NOT NULL,
			linked_round_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			sealed_at TEXT,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_rounds_line ON inspection_rounds(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS inspection_entries(
			id TEXT PRIMARY KEY,
			round_id TEXT NOT NULL REFERENCES inspection_rounds(id),
			section_id TEXT NOT NULL REFERENCES sections(id),
			result TEXT NOT NULL,
			note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			UNIQUE(round_id, section_id)
		)`,
		`CREATE TABLE IF NOT EXISTS anomalies(
			id TEXT PRIMARY KEY,
			round_id TEXT NOT NULL REFERENCES inspection_rounds(id),
			line_id TEXT NOT NULL,
			section_id TEXT NOT NULL REFERENCES sections(id),
			severity TEXT NOT NULL,
			work_order_id TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_anomalies_section ON anomalies(section_id, id)`,
		`CREATE TABLE IF NOT EXISTS load_tests(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			work_order_id TEXT NOT NULL DEFAULT '',
			load_pct REAL NOT NULL,
			result TEXT NOT NULL,
			tested_at TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_loadtests_line ON load_tests(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS rescue_plans(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			name TEXT NOT NULL,
			resources TEXT NOT NULL,
			status TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_plans_line ON rescue_plans(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS rescue_confirmations(
			id TEXT PRIMARY KEY,
			plan_id TEXT NOT NULL REFERENCES rescue_plans(id),
			line_id TEXT NOT NULL,
			confirmed_by TEXT NOT NULL,
			note TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_confirms_line ON rescue_confirmations(line_id, id)`,
		`CREATE TABLE IF NOT EXISTS permits(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL REFERENCES lines(id),
			load_test_id TEXT NOT NULL DEFAULT '',
			round_id TEXT NOT NULL DEFAULT '',
			confirmation_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL,
			conditions TEXT NOT NULL,
			issued_at TEXT,
			expires_at TEXT,
			version INTEGER NOT NULL DEFAULT 1,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_permits_line ON permits(line_id, id)`,
		`CREATE INDEX IF NOT EXISTS idx_permits_status ON permits(status, expires_at)`,
		`CREATE TABLE IF NOT EXISTS alerts(
			id TEXT PRIMARY KEY,
			line_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			level TEXT NOT NULL,
			message TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_alerts_line ON alerts(line_id, kind, created_at)`,
		`CREATE TABLE IF NOT EXISTS audit_events(
			id TEXT PRIMARY KEY,
			entity TEXT NOT NULL,
			entity_id TEXT NOT NULL,
			action TEXT NOT NULL,
			actor TEXT NOT NULL,
			payload TEXT NOT NULL,
			created_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_events(entity, entity_id, id)`,
		`CREATE TABLE IF NOT EXISTS job_runs(
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			status TEXT NOT NULL,
			attempts INTEGER NOT NULL DEFAULT 0,
			max_attempts INTEGER NOT NULL DEFAULT 5,
			last_error TEXT NOT NULL DEFAULT '',
			run_after TEXT NOT NULL,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_jobs_pick ON job_runs(status, run_after)`,
		`CREATE TABLE IF NOT EXISTS idempotency_keys(
			key TEXT NOT NULL,
			endpoint TEXT NOT NULL,
			request_hash TEXT NOT NULL,
			response TEXT NOT NULL,
			status_code INTEGER NOT NULL,
			created_at TEXT NOT NULL,
			PRIMARY KEY(endpoint, key)
		)`,
	},
}

// Migrate 将数据库迁移到最新 schema 版本，迁移记录写入 PRAGMA user_version。
func Migrate(ctx context.Context, db *sql.DB) error {
	var current int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return fmt.Errorf("读取 schema 版本失败: %w", err)
	}
	for v := current + 1; v <= schemaVersion; v++ {
		stmts, ok := migrations[v]
		if !ok {
			return fmt.Errorf("缺少版本 %d 的迁移脚本", v)
		}
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("开启迁移事务失败: %w", err)
		}
		for _, stmt := range stmts {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("执行迁移 v%d 失败: %w", v, err)
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("写入 schema 版本失败: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("提交迁移 v%d 失败: %w", v, err)
		}
	}
	return nil
}
