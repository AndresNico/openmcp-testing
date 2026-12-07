package discovery

import (
	"context"
	"encoding/json"
	"testing"

	discoverypkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	discoveryvpkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	"github.com/stretchr/testify/require"
	k8sruntime "k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	v2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	ocmv1alpha1 "ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

const testNamespace = "openmcp-system"

// TestComponentResolves verifies that a ComponentInput with ImageAccessURL/ChartAccessURL set gets
// an "image" and a "helmChart" resource.
func TestComponentResolves(t *testing.T) {
	ctx := context.Background()
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"crossplane": {
				Components: []ComponentInput{{
					Version:        "v1.0.0",
					ImageAccessURL: "ghcr.io/openmcp-project/crossplane-image:2.4.2",
					ChartAccessURL: "ghcr.io/openmcp-project/crossplane-chart:2.4.2",
				}},
			},
		},
	}
	setup.applyDefaults()

	cl := fakeClient(t, buildObjects(t, setup)...)

	disc := &ocmv1alpha1.Discovery{}
	key := client.ObjectKey{Namespace: testNamespace, Name: discoveryObjectName(setup.Provider, "crossplane")}
	require.NoError(t, cl.Get(ctx, key, disc))

	descs := componentDescriptors(t, disc)
	require.Len(t, descs, 1)
	comp := descs["crossplane"]
	require.Equal(t, "v1.0.0", comp.Component.Version)

	require.Equal(t, "ghcr.io/openmcp-project/crossplane-image:2.4.2", resourceURL(t, comp, "image"))
	require.Equal(t, "ghcr.io/openmcp-project/crossplane-chart:2.4.2", resourceURL(t, comp, "helmChart"))
}

// TestAdditionalResourcesResolve verifies that components built with additional resources
// can be resolved by the real extensibility-utils resolver.
func TestAdditionalResourcesResolve(t *testing.T) {
	ctx := context.Background()
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"providers": {
				Components: []ComponentInput{
					{
						Name:                "provider-btp",
						Version:             "v2.3.2",
						AdditionalResources: []ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/sap/crossplane-provider-btp:v2.3.2"}},
					},
					{
						Name:                "provider-kubernetes",
						Version:             "v1.4.1",
						AdditionalResources: []ResourceInput{{Type: discoveryvpkg.TypeImage, URL: "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1"}},
					},
				},
			},
		},
	}
	setup.applyDefaults()
	cl := fakeClient(t, buildObjects(t, setup)...)

	disc := &ocmv1alpha1.Discovery{}
	key := client.ObjectKey{Namespace: testNamespace, Name: discoveryObjectName(setup.Provider, "providers")}
	require.NoError(t, cl.Get(ctx, key, disc))

	descs := componentDescriptors(t, disc)
	require.Len(t, descs, 2)

	require.Equal(t, "v2.3.2", descs["provider-btp"].Component.Version)
	require.Equal(t, "ghcr.io/sap/crossplane-provider-btp:v2.3.2", resourceURL(t, descs["provider-btp"], discoverypkg.TypeImage))

	require.Equal(t, "v1.4.1", descs["provider-kubernetes"].Component.Version)
	require.Equal(t, "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1", resourceURL(t, descs["provider-kubernetes"], discoverypkg.TypeImage))
}

// TestDiscoveryWithoutComponentsIsEmpty verifies that a discovery ID with no Components
// entry yields a Discovery with no components.
func TestDiscoveryWithoutComponentsIsEmpty(t *testing.T) {
	setup := DiscoverySetup{
		Provider: "crossplane",
		Discoveries: map[string]DiscoveryEntry{
			"crossplane": {},
		},
	}
	setup.applyDefaults()

	disc, err := discoveryObject(setup, "crossplane", testNamespace)
	require.NoError(t, err)
	require.Empty(t, disc.Status.Components)
}

func buildObjects(t *testing.T, s DiscoverySetup) []client.Object {
	t.Helper()
	s.applyDefaults()
	comp, err := baseComponentObject(s, testNamespace)
	require.NoError(t, err)
	objs := []client.Object{comp}
	for _, discID := range discoveryIDs(s) {
		disc, err := discoveryObject(s, discID, testNamespace)
		require.NoError(t, err)
		objs = append(objs, disc)
	}
	return objs
}

func fakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	scheme := k8sruntime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	require.NoError(t, ocmv1alpha1.AddToScheme(scheme))
	return fake.NewClientBuilder().
		WithScheme(scheme).
		WithObjects(objs...).
		WithStatusSubresource(&ocmv1alpha1.Discovery{}, &ocmv1alpha1.Component{}).
		Build()
}

// componentDescriptors decodes the component descriptors stored in a Discovery's status.
func componentDescriptors(t *testing.T, disc *ocmv1alpha1.Discovery) map[string]v2.Descriptor {
	t.Helper()
	out := make(map[string]v2.Descriptor, len(disc.Status.Components))
	for _, raw := range disc.Status.Components {
		var desc v2.Descriptor
		require.NoError(t, json.Unmarshal(raw.Raw, &desc))
		out[desc.Component.Name] = desc
	}
	return out
}

// resourceURL returns the OCI image reference of the first resource of the given type.
func resourceURL(t *testing.T, desc v2.Descriptor, resType discoverypkg.ResourceIdentifier) string {
	t.Helper()
	for _, r := range desc.Component.Resources {
		if r.Type != string(resType) {
			continue
		}
		require.NotNil(t, r.Access, "resource %q has no access", r.Name)
		var access struct {
			ImageReference string `json:"imageReference"`
		}
		require.NoError(t, json.Unmarshal(r.Access.Data, &access))
		return access.ImageReference
	}
	t.Fatalf("no resource of type %q in component %q", resType, desc.Component.Name)
	return ""
}
