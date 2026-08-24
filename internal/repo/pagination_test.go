package repo_test

import (
	"context"
	"testing"

	"sudao/internal/domain"
	"sudao/internal/repo"
	"sudao/internal/testutil"
)

// TestStablePagination 校验稳定分页：
// 25 条线路按 id 游标分 3 页取完，无缺漏无重复；
// 翻页过程中插入的新记录仅出现在最后一页之后，不扰动已翻过的页。
func TestStablePagination(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()

	ids := []string{}
	for i := 0; i < 25; i++ {
		line := domain.Line{
			ID: domain.NewID("ln", env.Clock.Now()), Code: codeOf(i),
			Name: "分页线路", Region: "测试山区",
			Status: domain.LineDraft, Version: 1,
			CreatedAt: env.Clock.Now(), UpdatedAt: env.Clock.Now(),
		}
		env.Must(repo.Lines.Insert(ctx, env.Deps.DB, line))
		ids = append(ids, line.ID)
		env.Clock.Add(1) // 保证 id 严格递增
	}

	// 第一页。
	p1, err := repo.Lines.List(ctx, env.Deps.DB, "", 10, "")
	env.Must(err)
	if len(p1.Items) != 10 || p1.NextCursor == "" {
		t.Fatalf("第一页应返回 10 条且存在下一游标")
	}
	// 翻页间隙插入新记录。
	env.Clock.Add(1)
	extra := domain.Line{
		ID: domain.NewID("ln", env.Clock.Now()), Code: "EXTRA-1",
		Name: "插队线路", Region: "测试山区",
		Status: domain.LineDraft, Version: 1,
		CreatedAt: env.Clock.Now(), UpdatedAt: env.Clock.Now(),
	}
	env.Must(repo.Lines.Insert(ctx, env.Deps.DB, extra))

	// 第二、三页。
	p2, err := repo.Lines.List(ctx, env.Deps.DB, p1.NextCursor, 10, "")
	env.Must(err)
	p3, err := repo.Lines.List(ctx, env.Deps.DB, p2.NextCursor, 10, "")
	env.Must(err)

	got := []string{}
	for _, l := range p1.Items {
		got = append(got, l.ID)
	}
	for _, l := range p2.Items {
		got = append(got, l.ID)
	}
	for _, l := range p3.Items {
		got = append(got, l.ID)
	}
	if len(got) != 26 {
		t.Fatalf("三页合计应覆盖 26 条记录，实际 %d", len(got))
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] {
			t.Fatalf("分页结果出现重复 id: %s", id)
		}
		seen[id] = true
	}
	for _, id := range ids {
		if !seen[id] {
			t.Fatalf("分页结果缺少 id: %s", id)
		}
	}
	if !seen[extra.ID] {
		t.Fatalf("翻页间隙插入的记录应出现在后续页中")
	}
	// 已翻过页内容不受新插入影响：第一页游标仍是第 10 条。
	if p1.NextCursor != ids[9] {
		t.Fatalf("游标应稳定指向第一页最后一条")
	}
}

// TestPaginationWithStatusFilter 校验带状态过滤的稳定分页。
func TestPaginationWithStatusFilter(t *testing.T) {
	env := testutil.NewEnv(t)
	ctx := context.Background()
	for i := 0; i < 7; i++ {
		status := domain.LineDraft
		if i%2 == 0 {
			status = domain.LineActive
		}
		line := domain.Line{
			ID: domain.NewID("ln", env.Clock.Now()), Code: codeOf(100 + i),
			Name: "过滤线路", Region: "测试山区",
			Status: status, Version: 1,
			CreatedAt: env.Clock.Now(), UpdatedAt: env.Clock.Now(),
		}
		env.Must(repo.Lines.Insert(ctx, env.Deps.DB, line))
		env.Clock.Add(1)
	}
	page, err := repo.Lines.List(ctx, env.Deps.DB, "", 2, string(domain.LineActive))
	env.Must(err)
	if len(page.Items) != 2 || page.NextCursor == "" {
		t.Fatalf("过滤分页应返回 2 条且存在下一游标")
	}
	page2, err := repo.Lines.List(ctx, env.Deps.DB, page.NextCursor, 2, string(domain.LineActive))
	env.Must(err)
	total := len(page.Items) + len(page2.Items)
	if page2.NextCursor != "" {
		page3, err := repo.Lines.List(ctx, env.Deps.DB, page2.NextCursor, 2, string(domain.LineActive))
		env.Must(err)
		total += len(page3.Items)
	}
	if total != 4 {
		t.Fatalf("运营中线路应为 4 条，实际 %d", total)
	}
}

// codeOf 生成测试用线路代码。
func codeOf(i int) string {
	return "PAG-" + string(rune('A'+i/26)) + string(rune('A'+i%26))
}
