package discovery

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"

	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	"k8s.io/apimachinery/pkg/util/yaml"
	"k8s.io/klog/v2"
	"sigs.k8s.io/e2e-framework/klient/decoder"
	"sigs.k8s.io/e2e-framework/klient/k8s"
	"sigs.k8s.io/e2e-framework/klient/wait"
	"sigs.k8s.io/e2e-framework/klient/wait/conditions"
	"sigs.k8s.io/e2e-framework/pkg/envconf"
)

var (
	//go:embed ocm_crds.yaml
	crdsFile []byte
)

// InstallOCMCRDs parses the embedded CRDs, applies them to the cluster and waits for them to be ready.
func InstallOCMCRDs(ctx context.Context, c *envconf.Config, opts ...wait.Option) error {
	crds, err := parse()
	if err != nil {
		return err
	}
	if err := apiextensionsv1.AddToScheme(c.Client().Resources().GetScheme()); err != nil {
		return fmt.Errorf("register apiextensions scheme: %w", err)
	}
	for _, crd := range crds {
		klog.Infof("install ocm crd: %s", crd.GetName())
		if err := decoder.CreateIgnoreAlreadyExists(c.Client().Resources())(ctx, crd); err != nil {
			return err
		}
		if err = wait.For(conditions.New(c.Client().Resources()).ResourceMatch(crd, crdEstablished), opts...); err != nil {
			return fmt.Errorf("install crd %s: %w", crd.GetName(), err)
		}
	}
	return nil
}

// parse reads a set of embedded CRDs.
func parse() ([]*apiextensionsv1.CustomResourceDefinition, error) {
	crds := []*apiextensionsv1.CustomResourceDefinition{}
	decoder := yaml.NewYAMLOrJSONDecoder(bytes.NewReader(crdsFile), 100)

	for {
		crd := &apiextensionsv1.CustomResourceDefinition{}

		err := decoder.Decode(crd)
		if errors.Is(err, io.EOF) {
			return crds, nil
		}
		if err != nil {
			return nil, err
		}

		if crd.Name == "" {
			continue
		}
		crds = append(crds, crd)
	}
}

func crdEstablished(object k8s.Object) bool {
	crd, ok := object.(*apiextensionsv1.CustomResourceDefinition)
	if !ok {
		return false
	}
	for _, cond := range crd.Status.Conditions {
		if cond.Type == apiextensionsv1.Established && cond.Status == apiextensionsv1.ConditionTrue {
			return true
		}
	}
	return false
}
