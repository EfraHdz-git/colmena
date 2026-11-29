package discover

import (
	"testing"

	"github.com/EfraHdz-git/colmena/internal/connectors/denue"
)

func TestCampusKeyMergesLevelsAtSameAddress(t *testing.T) {
	pre := denue.Record{ID: "1", Street: "Paseo del Iris", ExtNumber: "45", PostalCode: "45230"}
	pri := denue.Record{ID: "2", Street: "PASEO DEL IRÍS ", ExtNumber: "45", PostalCode: "45230"}
	if CampusKey(pre) != CampusKey(pri) {
		t.Errorf("same address should share a key: %q vs %q", CampusKey(pre), CampusKey(pri))
	}
}

func TestCampusKeyWithoutNumberIsUnique(t *testing.T) {
	a := denue.Record{ID: "1", Street: "Av. Patria", ExtNumber: "SN", PostalCode: "45110"}
	b := denue.Record{ID: "2", Street: "Av. Patria", ExtNumber: "SN", PostalCode: "45110"}
	if CampusKey(a) == CampusKey(b) {
		t.Errorf("records without a street number must not merge: %q", CampusKey(a))
	}
}

func TestNewIDIsLowercaseUUID(t *testing.T) {
	id := newID()
	if len(id) != 36 || id[14] != '4' {
		t.Errorf("unexpected id %q", id)
	}
}
