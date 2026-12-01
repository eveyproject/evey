package grpcapi

import (
	"path/filepath"
	"testing"

	eveyv1 "github.com/eveyproject/evey/gen/evey/v1"
	applibrary "github.com/eveyproject/evey/internal/app/library"
	libfakes "github.com/eveyproject/evey/internal/domain/library/fakes"
	eveyi18n "github.com/eveyproject/evey/internal/pkg/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestTrashMediaItems_RefusesAnUnknownReason(t *testing.T) {
	d, root, audits := newTrashBatchHandler(t)
	_, err := d.TrashMediaItems(ctxWithClaims("adm-1", "prf-adm", true), &eveyv1.TrashMediaItemsRequest{Ids: []string{"m1"}, Reason: "tidy"})
	assert.Equal(t, codes.InvalidArgument, status.Code(err))
	assert.Equal(t, "errors.media.trash_reason_invalid", eveyi18n.ErrorKey(err))
	assert.FileExists(t, filepath.Join(root, "films", "Dune.mkv"))
	assert.Zero(t, audits("trash_media_items"))
}

// The reason, the kept copy and who asked reach the record, and the listing
// gives them back with the file.
func TestTrashMediaItems_RecordsWhyAndTheListingSaysIt(t *testing.T) {
	d, root, _ := newTrashBatchHandler(t)
	d.libCmd.WithTrashRecords(libfakes.NewFakeTrashRecordRepo(), nil, t.TempDir())
	ctx := ctxWithClaims("adm-1", "prf-adm", true)

	_, err := d.TrashMediaItems(ctx, &eveyv1.TrashMediaItemsRequest{
		Ids: []string{"m1"}, Reason: "duplicate",
		Kept: []*eveyv1.TrashKept{{Id: "m1", KeptId: "m2"}, {Id: "m1", KeptId: ""}, {Id: "ghost", KeptId: "m2"}},
	})
	require.NoError(t, err)
	_, err = d.TrashMediaItem(ctx, &eveyv1.TrashMediaItemRequest{Id: "m2"})
	require.NoError(t, err)

	list, err := d.ListTrashedMedia(ctx, &eveyv1.ListTrashedMediaRequest{})
	require.NoError(t, err)
	byPath := map[string]*eveyv1.TrashedMedia{}
	for _, it := range list.Items {
		byPath[it.TrashedPath] = it
	}
	dune := byPath[filepath.Join(root, applibrary.TrashDirName, "films", "Dune.mkv")]
	require.NotNil(t, dune)
	assert.Equal(t, "Dune.mkv", dune.Title)
	assert.Equal(t, "movie", dune.ItemType)
	assert.Equal(t, "duplicate", dune.Reason)
	assert.Equal(t, filepath.Join(root, "films", "Heat.mkv"), dune.KeptPath, "read from the kept item's row")
	assert.Equal(t, "adm-1", dune.TrashedBy)
	assert.False(t, dune.HasPoster)
	heat := byPath[filepath.Join(root, applibrary.TrashDirName, "films", "Heat.mkv")]
	require.NotNil(t, heat)
	assert.Empty(t, heat.Reason, "the single move gives no reason")
	assert.Equal(t, "adm-1", heat.TrashedBy)
}
