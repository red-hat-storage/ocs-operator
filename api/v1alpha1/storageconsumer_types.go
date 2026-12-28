/*
Copyright 2021 Red Hat OpenShift Container Storage.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1alpha1

import (
	rookCephv1 "github.com/rook/rook/pkg/apis/ceph.rook.io/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// StorageConsumerState represent a StorageConsumer's state
type StorageConsumerState string

const (
	// StorageConsumerStateReady represents Ready state of StorageConsumer
	StorageConsumerStateReady StorageConsumerState = "Ready"
	// StorageConsumerStateConfiguring represents Configuring state of StorageConsumer
	StorageConsumerStateConfiguring StorageConsumerState = "Configuring"
	// StorageConsumerStateDeleting represents Deleting state of StorageConsumer
	StorageConsumerStateDeleting StorageConsumerState = "Deleting"
	// StorageConsumerStateFailed represents Failed state of StorageConsumer
	StorageConsumerStateFailed StorageConsumerState = "Failed"
	// StorageConsumerStateNotEnabled represents NotEnabled state of StorageConsumer
	StorageConsumerStateNotEnabled StorageConsumerState = "NotEnabled"
)

// StorageConsumerSpec defines the desired state of StorageConsumer
// +kubebuilder:validation:XValidation:rule="!(has(self.storageQuotaInGiB) && has(oldSelf.storageQuotaInGiB) && self.storageQuotaInGiB < oldSelf.storageQuotaInGiB && self.storageQuotaInGiB != 0)",message="storageQuotaInGiB cannot be decreased unless setting to 0"
type StorageConsumerSpec struct {
	// Enable flag ignores a reconcile if set to false
	Enable bool `json:"enable,omitempty"`
	// StorageQuotaInGiB describes quota for the consumer
	// +optional
	StorageQuotaInGiB int `json:"storageQuotaInGiB,omitempty"`
	// RGWAccountQuota sets the storage quota and resource limits on this consumer's RGW Account.
	// Removing a field resets it to the Ceph default.
	// +optional
	RGWAccountQuota *rookCephv1.AccountQuotaSpec `json:"rgwAccountQuota,omitempty"`
	// +optional
	ResourceNameMappingConfigMap corev1.LocalObjectReference `json:"resourceNameMappingConfigMap,omitempty"`
	// +optional
	StorageClasses []StorageClassSpec `json:"storageClasses,omitempty"`
	// +optional
	VolumeSnapshotClasses []VolumeSnapshotClassSpec `json:"volumeSnapshotClasses,omitempty"`
	// +optional
	VolumeGroupSnapshotClasses []VolumeGroupSnapshotClassSpec `json:"volumeGroupSnapshotClasses,omitempty"`
	// +optional
	VolumeReplicationClasses []VolumeReplicationClassSpec `json:"volumeReplicationClasses,omitempty"`
	// +optional
	VolumeGroupReplicationClasses []VolumeGroupReplicationClassSpec `json:"volumeGroupReplicationClasses,omitempty"`
	// +optional
	NetworkFenceClasses []NetworkFenceClassesSpec `json:"networkFenceClasses,omitempty"`
	// +optional
	VolumeAttributesClasses []VolumeAttributesClassesSpec `json:"volumeAttributesClasses,omitempty"`
	// ClientCAConfigMap references a configmap containing the CA certificate used to validate client certificates.
	// The configmap must contain a key named "ca.crt" with the PEM-encoded CA certificate.
	// +optional
	ClientCAConfigMap corev1.LocalObjectReference `json:"clientCAConfigMap,omitempty"`
	// ClientSAN specifies the expected DNS Subject Alternative Name (SAN) in the client certificate.
	// +optional
	ClientSAN string `json:"clientSAN,omitempty"`
}

type CommonClassSpec struct {
	// +required
	Name string `json:"name"`
	// +optional
	Rename string `json:"rename,omitempty"`
	// +optional
	Aliases []string `json:"aliases,omitempty"`
}

func (c CommonClassSpec) GetName() string {
	return c.Name
}

func (c CommonClassSpec) GetRename() string {
	return c.Rename
}

func (c CommonClassSpec) GetAliases() []string {
	return c.Aliases
}

type StorageClassSpec struct {
	CommonClassSpec `json:",inline"`
}

type VolumeSnapshotClassSpec struct {
	CommonClassSpec `json:",inline"`
}

type VolumeGroupSnapshotClassSpec struct {
	CommonClassSpec `json:",inline"`
}

type VolumeReplicationClassSpec struct {
	CommonClassSpec `json:",inline"`
}

type VolumeGroupReplicationClassSpec struct {
	CommonClassSpec `json:",inline"`
}

type NetworkFenceClassesSpec struct {
	CommonClassSpec `json:",inline"`
}

type VolumeAttributesClassesSpec struct {
	CommonClassSpec `json:",inline"`
}

// CephResourcesSpec hold details of created ceph resources required for external storage
type CephResourcesSpec struct {
	// Kind describes the kind of created ceph resource
	Kind string `json:"kind,omitempty"`
	// Name describes the name of created ceph resource
	Name string `json:"name,omitempty"`
	// Phase describes the phase of created ceph resource
	Phase string `json:"status,omitempty"`
	// CephClients holds the name of CephClients mapped to the created ceph resource
	CephClients map[string]string `json:"cephClients,omitempty"`
}

// StorageConsumerStatus defines the observed state of StorageConsumer
type StorageConsumerStatus struct {
	// State describes the state of StorageConsumer
	State StorageConsumerState `json:"state,omitempty"`
	// +optional
	Message string `json:"message,omitempty"`
	// CephResources provide details of created ceph resources required for external storage
	// +kubebuilder:deprecatedversion:warning="This field has been deprecated and will be removed in future."
	CephResources []*CephResourcesSpec `json:"cephResources,omitempty"`
	// Timestamp of last heartbeat received from consumer
	LastHeartbeat metav1.Time `json:"lastHeartbeat,omitempty"`
	// Information of storage client received from consumer
	// +optional
	// +nullable
	Client                       *ClientStatus               `json:"client,omitempty"`
	ResourceNameMappingConfigMap corev1.LocalObjectReference `json:"resourceNameMappingConfigMap,omitempty"`
	OnboardingTicketSecret       corev1.LocalObjectReference `json:"onboardingTicketSecret,omitempty"`
}

// ClientStatus is the information pushed from connected storage client
type ClientStatus struct {
	// StorageClient Platform Version
	// +optional
	PlatformVersion string `json:"platformVersion,omitempty"`

	// StorageClient Operator Version
	// +optional
	OperatorVersion string `json:"operatorVersion,omitempty"`

	// Client Operator Namespace
	// +optional
	OperatorNamespace string `json:"operatorNamespace,omitempty"`

	// ClusterID is the id of the openshift cluster
	// +optional
	ClusterID string `json:"clusterId,omitempty"`

	// ClusterName is the name of the openshift cluster
	// +optional
	ClusterName string `json:"clusterName,omitempty"`

	// Name is the name of connected storageclient
	// +optional
	Name string `json:"name,omitempty"`

	// StorageQuotaUtilizationRatio is the ratio of utilized quota of connected client
	// +optional
	StorageQuotaUtilizationRatio float64 `json:"storageQuotaUtilizationRatio,omitempty"`

	// CephFsPvCount is the number of CephFS PVs on the connected client.
	// Nil means the client has not yet reported a count, as distinct from a
	// reported count of zero.
	// +optional
	CephFsPvCount *uint32 `json:"cephFsPvCount,omitempty"`

	// CephFsVolumeSnapshotContentCount is the number of CephFS VolumeSnapshotContents on the connected client.
	// Nil means the client has not yet reported a count, as distinct from a
	// reported count of zero.
	// +optional
	CephFsVolumeSnapshotContentCount *uint32 `json:"cephFsVolumeSnapshotContentCount,omitempty"`

	// ID is the k8s UID of connected storageclient
	// +optional
	ID string `json:"clientId,omitempty"`
}

//+kubebuilder:object:root=true
//+kubebuilder:subresource:status

// StorageConsumer is the Schema for the storageconsumers API
type StorageConsumer struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   StorageConsumerSpec   `json:"spec,omitempty"`
	Status StorageConsumerStatus `json:"status,omitempty"`
}

//+kubebuilder:object:root=true

// StorageConsumerList contains a list of StorageConsumer
type StorageConsumerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []StorageConsumer `json:"items"`
}
