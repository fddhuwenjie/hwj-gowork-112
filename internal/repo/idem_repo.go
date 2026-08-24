package repo

import (
	"context"

	"sudao/internal/store/sqlite"
)

// IdemRecord 为一条幂等键记录。
type IdemRecord struct {
	Endpoint    string `json:"endpoint"`
	Key         string `json:"key"`
	RequestHash string `json:"request_hash"`
	Response    string `json:"response"`
	StatusCode  int    `json:"status_code"`
	CreatedAt   string `json:"created_at"`
}

// IdemRepo 为通用幂等键仓储，endpoint+key 联合主键。
type IdemRepo struct{}

// Get 查询幂等键记录。
func (IdemRepo) Get(ctx context.Context, q sqlite.Querier, endpoint, key string) (IdemRecord, error) {
	var r IdemRecord
	err := q.QueryRowContext(ctx,
		`SELECT endpoint, key, request_hash, response, status_code, created_at
		 FROM idempotency_keys WHERE endpoint=? AND key=?`, endpoint, key).
		Scan(&r.Endpoint, &r.Key, &r.RequestHash, &r.Response, &r.StatusCode, &r.CreatedAt)
	return r, err
}

// Insert 保存幂等键与响应快照。
func (IdemRepo) Insert(ctx context.Context, q sqlite.Querier, r IdemRecord) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO idempotency_keys(endpoint, key, request_hash, response, status_code, created_at)
		 VALUES(?,?,?,?,?,?)`,
		r.Endpoint, r.Key, r.RequestHash, r.Response, r.StatusCode, r.CreatedAt)
	return err
}
