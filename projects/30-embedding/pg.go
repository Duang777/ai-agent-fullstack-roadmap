package embedding

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Literal 把向量写成 pgvector 的文本格式 '[1,2,3]'。不依赖 pgvector-go，方便看清楚到底发了什么。
func Literal(v Vec) string {
	var b strings.Builder
	b.WriteByte('[')
	for i, x := range v {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(x), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

// Store 是一张带 embedding 列的表。每个 Store 用自己的 schema，测试之间互不干扰。
type Store struct {
	Pool   *pgxpool.Pool
	Schema string
	Dim    int
}

func OpenStore(ctx context.Context, url, schema string, dim int) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	s := &Store{Pool: pool, Schema: schema, Dim: dim}
	ddl := fmt.Sprintf(`
CREATE EXTENSION IF NOT EXISTS vector;
DROP SCHEMA IF EXISTS %[1]s CASCADE;
CREATE SCHEMA %[1]s;
CREATE TABLE %[1]s.items (
  id        int PRIMARY KEY,
  category  int NOT NULL,
  embedding vector(%[2]d) NOT NULL
);`, schema, dim)
	if _, err := pool.Exec(ctx, ddl); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close(ctx context.Context) {
	s.Pool.Exec(ctx, "DROP SCHEMA IF EXISTS "+s.Schema+" CASCADE")
	s.Pool.Close()
}

// Insert 批量写入：把向量作为 text[] 传过去，在 SQL 里 cast 成 vector。
func (s *Store) Insert(ctx context.Context, data []Vec, category func(id int) int) error {
	const batch = 1000
	for start := 0; start < len(data); start += batch {
		end := min(start+batch, len(data))
		ids := make([]int32, 0, end-start)
		cats := make([]int32, 0, end-start)
		vecs := make([]string, 0, end-start)
		for id := start; id < end; id++ {
			ids = append(ids, int32(id))
			cats = append(cats, int32(category(id)))
			vecs = append(vecs, Literal(data[id]))
		}
		_, err := s.Pool.Exec(ctx, fmt.Sprintf(
			`INSERT INTO %s.items (id, category, embedding)
			 SELECT * FROM unnest($1::int[], $2::int[], $3::text[]::vector[])`, s.Schema), ids, cats, vecs)
		if err != nil {
			return err
		}
	}
	return nil
}

// Settings 是一次查询要用的会话参数，在事务里用 SET LOCAL，只影响这一次。
type Settings map[string]string

// Query 在一个事务里先 SET LOCAL 再执行查询，返回 id 列表。
func (s *Store) Query(ctx context.Context, set Settings, sql string, args ...any) ([]int, error) {
	var out []int
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		for k, v := range set {
			if _, err := tx.Exec(ctx, fmt.Sprintf("SET LOCAL %s = %s", k, v)); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, strings.ReplaceAll(sql, "{t}", s.Schema+".items"), args...)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowTo[int])
		return err
	})
	return out, err
}

// Explain 返回查询计划的文本，用来确认有没有走索引。
func (s *Store) Explain(ctx context.Context, sql string, args ...any) (string, error) {
	rows, err := s.Pool.Query(ctx, "EXPLAIN "+strings.ReplaceAll(sql, "{t}", s.Schema+".items"), args...)
	if err != nil {
		return "", err
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return strings.Join(lines, "\n"), err
}

func (s *Store) Exec(ctx context.Context, sql string) error {
	_, err := s.Pool.Exec(ctx, strings.ReplaceAll(sql, "{t}", s.Schema+".items"))
	return err
}
