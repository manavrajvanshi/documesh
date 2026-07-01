// Package tenancy_test validates the plane separation contract.
// TestPlaneSeparation ensures that controlplane packages only accept ControlStore,
// and dataplane packages only accept DataStore — not each other's handles.
package tenancy_test

import (
	"testing"

	"github.com/zamp/document-processor/internal/controlplane"
	"github.com/zamp/document-processor/internal/controlplane/auth"
	"github.com/zamp/document-processor/internal/controlplane/billing"
	"github.com/zamp/document-processor/internal/controlplane/tenants"
	"github.com/zamp/document-processor/internal/controlplane/usage"
	"github.com/zamp/document-processor/internal/dataplane"
	"github.com/zamp/document-processor/internal/dataplane/documents"
	"github.com/zamp/document-processor/internal/dataplane/search"
	"github.com/zamp/document-processor/internal/dataplane/stats"
	"github.com/zamp/document-processor/internal/platform/config"
)

// TestPlaneSeparation_ControlplaneAcceptsOnlyControlStore verifies that controlplane
// service constructors accept *controlplane.ControlStore, not *dataplane.DataStore.
// This is a compile-time check expressed as a type-assignment test.
func TestPlaneSeparation_ControlplaneAcceptsOnlyControlStore(t *testing.T) {
	t.Helper()

	// Verify that all controlplane constructors accept *ControlStore.
	// If any of these lines fail to compile, the plane boundary is broken.
	var cs *controlplane.ControlStore

	_ = auth.NewService(cs, "secret", nil)
	_ = billing.NewService(cs, config.BillingConfig{})
	_ = tenants.NewRepository(cs)
	_ = usage.NewRepository(cs)

	t.Log("controlplane constructors correctly accept *ControlStore")
}

// TestPlaneSeparation_DataplaneAcceptsOnlyDataStore verifies that dataplane
// service constructors accept *dataplane.DataStore, not *controlplane.ControlStore.
func TestPlaneSeparation_DataplaneAcceptsOnlyDataStore(t *testing.T) {
	t.Helper()

	// Verify that all dataplane constructors accept *DataStore.
	var ds *dataplane.DataStore

	_ = documents.NewHandler(ds)
	_ = search.NewHandler(ds)
	_ = stats.NewHandler(ds)
	_ = search.NewSQLSearchBackend(ds)

	t.Log("dataplane constructors correctly accept *DataStore")
}
