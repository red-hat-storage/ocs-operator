package storagecluster

import (
	"testing"

	rookCephv1 "github.com/rook/rook/pkg/apis/ceph.rook.io/v1"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func Test_getCephNetworkAnnotationValue(t *testing.T) {
	makeMultusSpec := func(public, cluster string) *rookCephv1.NetworkSpec {
		s := &rookCephv1.NetworkSpec{
			Provider: rookCephv1.NetworkProviderMultus,
		}
		s.Selectors = map[rookCephv1.CephNetworkType]string{}
		if public != "" {
			s.Selectors[rookCephv1.CephNetworkPublic] = public
		}
		if cluster != "" {
			s.Selectors[rookCephv1.CephNetworkCluster] = cluster
		}
		return s
	}

	tests := []struct {
		name            string
		cephNetworkSpec *rookCephv1.NetworkSpec
		scNamespace     string
		want            string
		wantErr         bool
	}{
		{"nil network spec", nil, "ns", "", false},
		{"not multus", &rookCephv1.NetworkSpec{IPFamily: rookCephv1.IPv4}, "ns", "", false},
		{"multus no selectors", makeMultusSpec("", ""), "ns", "", true},
		{"multus public", makeMultusSpec("odf-public", ""), "ns", `[{"name":"odf-public","namespace":"ns"}]`, false},
		{"multus cluster", makeMultusSpec("", "odf-cluster"), "ns", "", false},
		{"multus public and cluster", makeMultusSpec("odf-public", "odf-cluster"), "other-ns", `[{"name":"odf-public","namespace":"other-ns"}]`, false},
		{"multus public NAD in default ns", makeMultusSpec("default/odf-public", ""), "ns", `[{"name":"odf-public","namespace":"default"}]`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := getCephNetworkAnnotationValue(tt.cephNetworkSpec, tt.scNamespace)
			if (err != nil) != tt.wantErr {
				t.Errorf("getCephNetworkAnnotationValue() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("getCephNetworkAnnotationValue() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_updateClientConfigMapResourceProfile(t *testing.T) {
	// the fake reconciler already has the client operator ConfigMap
	r := createFakeStorageClusterReconciler(t)
	sc := mockStorageCluster.DeepCopy()
	clientConfig := &corev1.ConfigMap{}
	clientConfig.Name = ocsClientConfigMapName
	clientConfig.Namespace = sc.Namespace

	getProfile := func() (string, bool) {
		cm := &corev1.ConfigMap{}
		assert.NoError(t, r.Get(r.ctx, client.ObjectKeyFromObject(clientConfig), cm))
		profile, ok := cm.Data[resourceProfileKey]
		return profile, ok
	}

	sc.Spec.ResourceProfile = "Performance"
	assert.NoError(t, (&storageClient{}).updateClientConfigMap(r, sc))
	profile, ok := getProfile()
	assert.True(t, ok)
	assert.Equal(t, "performance", profile)

	sc.Spec.ResourceProfile = ""
	assert.NoError(t, (&storageClient{}).updateClientConfigMap(r, sc))
	_, ok = getProfile()
	assert.False(t, ok)
}
