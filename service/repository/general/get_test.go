package general_test

import (
	"context"
	"errors"
	"testing"

	"github.com/0xelden/common-libs-go/api"
	"github.com/0xelden/common-libs-go/serror"
	"github.com/0xelden/common-libs-go/service/repository/general"
)

type fixedLister struct {
	rows []TestDTO
	err  serror.SError
}

func (f fixedLister) List(context.Context, api.IndexParam) (api.RowIndex[TestDTO], serror.SError) {
	return api.RowIndex[TestDTO]{Rows: f.rows}, f.err
}

func getFrom(lister fixedLister) (TestDTO, serror.SError) {
	repo := general.NewRepositoryBuilder[TestDTO, TestDTO](nil, "t").WithOverride(lister).New()
	return repo.Get(context.Background(), api.ViewParam{Id: "6f1c1d2e-3b4a-4c5d-8e9f-0a1b2c3d4e5f"})
}

func TestGetMissingRowIsNotFound(t *testing.T) {
	_, serr := getFrom(fixedLister{})
	if serr == nil || !errors.Is(serr, api.ErrNotFound) {
		t.Fatalf("got %v, want api.ErrNotFound", serr)
	}
}

// A failed query must not be reported as a missing row (404): its error is
// kept so the handler answers it as the failure it is.
func TestGetKeepsTheListError(t *testing.T) {
	down := serror.New("connection refused")
	_, serr := getFrom(fixedLister{err: down})
	if serr == nil || errors.Is(serr, api.ErrNotFound) || serr.Error() != down.Error() {
		t.Fatalf("got %v, want the List error", serr)
	}
}
