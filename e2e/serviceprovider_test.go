package e2e

import (
	"context"
	"encoding/json/v2"
	"testing"
	"time"

	"github.com/openmcp-project/openmcp-testing/pkg/conditions"
	"github.com/openmcp-project/openmcp-testing/pkg/setup/dns"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
	"sigs.k8s.io/e2e-framework/pkg/features"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"

	discoverypkg "github.com/openmcp-project/extensibility-utils/pkg/discovery"
	"github.com/openmcp-project/openmcp-testing/pkg/clusterutils"
	"github.com/openmcp-project/openmcp-testing/pkg/providers"
	"github.com/stretchr/testify/require"
	v2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	ocmv1alpha1 "ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
)

func TestServiceProvider(t *testing.T) {
	basicProviderTest := features.New("provider test").
		Setup(dns.CreateExternalService()).
		Setup(providers.CreateMCP("test-mcp", wait.WithTimeout(2*time.Minute))).
		Setup(providers.ImportServiceProviderAPIs("serviceproviderobjects", wait.WithTimeout(time.Minute))).
		Setup(providers.ImportDomainAPIs("test-mcp", "domainobjects", wait.WithTimeout(time.Minute))).
		Assess("verify onboarding cluster objects", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			cfg, err := clusterutils.OnboardingConfig()
			if err != nil {
				t.Error(err)
				return ctx
			}
			assertDummyConfigMap(ctx, t, cfg)
			return ctx
		}).
		Assess("verify mcp cluster objects", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			cfg, err := clusterutils.MCPConfig(ctx, c, "test-mcp")
			if err != nil {
				t.Error(err)
				return ctx
			}
			assertDummyConfigMap(ctx, t, cfg)
			return ctx
		}).
		Assess("verify default gateway", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if installErr := gatewayv1.Install(c.Client().Resources().GetScheme()); installErr != nil {
				t.Error(installErr)
			}

			gateway := &gatewayv1.Gateway{}
			gateway.SetName("default")
			gateway.SetNamespace("openmcp-system")

			if err := wait.For(conditions.Match(gateway, c, "Accepted", corev1.ConditionTrue), wait.WithTimeout(time.Minute)); err != nil {
				t.Error(err)
			}
			return ctx
		}).
		Teardown(providers.DeleteMCP("test-mcp", wait.WithTimeout(time.Minute)))
	testenv.Test(t, basicProviderTest.Feature())
}

func TestDiscovery(t *testing.T) {
	crossplaneDiscName := "sp-crossplane-crossplane"
	providersDiscName := "sp-crossplane-providers"
	fluxDiscName := "sp-flux-flux"

	discoveryTest := features.New("discovery test").
		Assess("crossplane discovery object with component and resources is created and resolvable", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
				t.Fatalf("register ocm scheme: %v", err)
			}

			crossplaneDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, crossplaneDiscName, c.Namespace(), crossplaneDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), crossplaneDiscName, err)
			}
			crossplaneDescs := componentDescriptors(t, crossplaneDisc)
			require.Len(t, crossplaneDescs, 1)
			crossplaneCompVer := nameVer{Name: "crossplane", Version: "v1.0.0"}
			require.Equal(t, "v1.0.0", crossplaneDescs[crossplaneCompVer].Component.Version)
			require.Equal(t, "ghcr.io/openmcp-project/crossplane/image:v1.0.0", resourceURL(t, crossplaneDescs[crossplaneCompVer], discoverypkg.TypeImage))
			require.Equal(t, "ghcr.io/openmcp-project/crossplane/helmchart:v1.0.0", resourceURL(t, crossplaneDescs[crossplaneCompVer], discoverypkg.TypeChart))

			providerDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, providersDiscName, c.Namespace(), providerDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), providersDiscName, err)
			}
			providersDescs := componentDescriptors(t, providerDisc)
			require.Len(t, providersDescs, 2)
			btpCompVer := nameVer{Name: "provider-btp", Version: "v2.3.2"}
			require.Equal(t, "v2.3.2", providersDescs[btpCompVer].Component.Version)
			require.Equal(t, "ghcr.io/sap/crossplane-provider-btp:v2.3.2", resourceURL(t, providersDescs[btpCompVer], discoverypkg.TypeImage))
			k8sCompVer := nameVer{Name: "provider-kubernetes", Version: "v1.4.1"}
			require.Equal(t, "v1.4.1", providersDescs[k8sCompVer].Component.Version)
			require.Equal(t, "ghcr.io/crossplane-contrib/provider-kubernetes:v1.4.1", resourceURL(t, providersDescs[k8sCompVer], discoverypkg.TypeImage))

			return ctx
		}).
		Assess("flux discovery object with component and resources is created and resolvable", func(ctx context.Context, t *testing.T, c *envconf.Config) context.Context {
			if err := ocmv1alpha1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
				t.Fatalf("register ocm scheme: %v", err)
			}

			fluxDisc := &ocmv1alpha1.Discovery{}
			if err := c.Client().Resources().Get(ctx, fluxDiscName, c.Namespace(), fluxDisc); err != nil {
				t.Fatalf("get discovery %s/%s: %v", c.Namespace(), fluxDiscName, err)
			}
			fluxDescs := componentDescriptors(t, fluxDisc)
			require.Len(t, fluxDescs, 2)
			require.Equal(t, "ghcr.io/openmcp-project/flux/image:v1.0.0", resourceURL(t, fluxDescs[nameVer{Name: "flux", Version: "v1.0.0"}], discoverypkg.TypeImage))
			require.Equal(t, "ghcr.io/openmcp-project/flux/image:v2.0.0", resourceURL(t, fluxDescs[nameVer{Name: "flux", Version: "v2.0.0"}], discoverypkg.TypeImage))
			return ctx
		}).
		Feature()
	testenv.Test(t, discoveryTest)
}

func assertDummyConfigMap(ctx context.Context, t *testing.T, cfg *envconf.Config) {
	cm := &corev1.ConfigMap{}
	if err := cfg.Client().Resources().Get(ctx, "dummy", corev1.NamespaceDefault, cm); err != nil {
		t.Error(err)
		return
	}
	v, ok := cm.Data["foo"]
	if !ok || v != "bar" {
		t.Errorf("expected foo:bar; got: %t %v", ok, v)
	}
}

type nameVer struct {
	Name    string
	Version string
}

// componentDescriptors decodes the component descriptors stored in a Discovery's status.
func componentDescriptors(t *testing.T, disc *ocmv1alpha1.Discovery) map[nameVer]v2.Descriptor {
	t.Helper()
	out := make(map[nameVer]v2.Descriptor, len(disc.Status.Components))
	for _, raw := range disc.Status.Components {
		var desc v2.Descriptor
		require.NoError(t, json.Unmarshal(raw.Raw, &desc))
		out[nameVer{Name: desc.Component.Name, Version: desc.Component.Version}] = desc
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
