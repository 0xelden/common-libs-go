package general_test

import (
	"context"
	"testing"

	"github.com/0xelden/common-libs-go/api"
	"github.com/0xelden/common-libs-go/serror"
	"github.com/0xelden/common-libs-go/service/repository/general"
)

type stubLister struct{ called bool }

func (s *stubLister) List(context.Context, api.IndexParam) (api.RowIndex[TestDTO], serror.SError) {
	s.called = true
	return api.RowIndex[TestDTO]{}, nil
}

func indexParam(t *testing.T, filter string, sort ...string) api.IndexParam {
	t.Helper()
	param, err := api.NewIndexParamWithContext(context.Background(), &api.IndexParam{Filter: filter, Sort: sort})
	if err != nil {
		t.Fatalf("NewIndexParamWithContext: %v", err)
	}
	return *param
}

func TestRepositoryListColumnAllowList(t *testing.T) {
	lister := &stubLister{}
	repo := general.NewRepositoryBuilder[TestDTO, TestDTO](nil, "t").
		WithOverride(lister).
		WithColumnAllowList([]string{"id", "name"}, []string{"name"}).
		New()

	if _, serr := repo.List(context.Background(), indexParam(t, "result.password_hash~'$2a%'")); serr == nil {
		t.Fatal("filter on hidden column was accepted")
	}
	if _, serr := repo.List(context.Background(), indexParam(t, "", "password_hash:asc")); serr == nil {
		t.Fatal("sort on hidden column was accepted")
	}
	if lister.called {
		t.Fatal("List ran despite a rejected column")
	}
	if _, serr := repo.List(context.Background(), indexParam(t, "result.name~'a%'", "name:desc")); serr != nil {
		t.Fatalf("allowed columns rejected: %v", serr)
	}
	if !lister.called {
		t.Fatal("List did not run for allowed columns")
	}
}

// A repository without WithColumnAllowList allows no client column, but its
// own server-side filters (the Get path) still run.
func TestRepositoryListWithoutAllowListRejectsClientColumns(t *testing.T) {
	lister := &stubLister{}
	repo := general.NewRepositoryBuilder[TestDTO, TestDTO](nil, "t").WithOverride(lister).New()
	if _, serr := repo.List(context.Background(), indexParam(t, "result.name~'x'")); serr == nil {
		t.Fatal("repository without an allow list accepted a client filter")
	}
	if _, serr := repo.List(context.Background(), indexParam(t, "", "name:asc")); serr == nil {
		t.Fatal("repository without an allow list accepted a client sort")
	}
	if lister.called {
		t.Fatal("List ran despite a rejected column")
	}
	_, _ = repo.Get(context.Background(), api.ViewParam{Id: "6f1e4c9a-1b3d-4f2e-8a7c-5d9e0b1a2c3d"})
	if !lister.called {
		t.Fatal("Get's server-side id filter was rejected before reaching List")
	}
}
