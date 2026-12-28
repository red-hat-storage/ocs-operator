package storagecluster

import (
	"fmt"
	"maps"
	"strconv"
	"strings"

	ocsv1 "github.com/red-hat-storage/ocs-operator/api/v4/v1"
	ocsv1a1 "github.com/red-hat-storage/ocs-operator/api/v4/v1alpha1"
	"github.com/red-hat-storage/ocs-operator/v4/pkg/defaults"
	"github.com/red-hat-storage/ocs-operator/v4/pkg/util"

	ocsclientv1a1 "github.com/red-hat-storage/ocs-client-operator/api/v1alpha1"
	rookCephv1 "github.com/rook/rook/pkg/apis/ceph.rook.io/v1"
	corev1 "k8s.io/api/core/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const (
	ocsClientConfigMapName            = "ocs-client-operator-config"
	manageNoobaaSubKey                = "manageNoobaaSubscription"
	disableVersionChecksKey           = "disableVersionChecks"
	disableInstallPlanAutoApprovalKey = "disableInstallPlanAutoApproval"
	// disableS3EndpointProxyKey disables deploying the S3 endpoint reverse proxy for the local/internal client
	disableS3EndpointProxyKey = "disableS3EndpointProxy"
	// resourceProfileKey passes the StorageCluster resource profile to ocs-client-operator,
	// which uses it as a fallback when sizing the CSI node plugin
	resourceProfileKey = "resourceProfile"
	// cephNetworkAnnotationKey is the annotation key used to store network details used by ceph
	cniNetworksAnnotationKey = "k8s.v1.cni.cncf.io/networks"
)

type storageClient struct{}

var _ resourceManager = &storageClient{}

func (s *storageClient) ensureCreated(r *StorageClusterReconciler, storagecluster *ocsv1.StorageCluster) (reconcile.Result, error) {

	if err := s.updateClientConfigMap(r, storagecluster); err != nil {
		return reconcile.Result{}, err
	}

	storageClient := &ocsclientv1a1.StorageClient{}
	storageClient.Name = storagecluster.Name
	_, err := controllerutil.CreateOrUpdate(r.ctx, r.Client, storageClient, func() error {
		if storageClient.Status.ConsumerID == "" {
			localStorageConsumer := &ocsv1a1.StorageConsumer{}
			localStorageConsumer.Name = defaults.LocalStorageConsumerName
			localStorageConsumer.Namespace = storagecluster.Namespace
			if err := r.Get(r.ctx, client.ObjectKeyFromObject(localStorageConsumer), localStorageConsumer); err != nil {
				return fmt.Errorf("failed to get storageconsumer %s: %v", localStorageConsumer.Name, err)
			} else if localStorageConsumer.Status.OnboardingTicketSecret.Name == "" {
				return fmt.Errorf("no reference to onboarding secret found in storageconsumer %s status", localStorageConsumer.Name)
			}

			onboardingSecret := &corev1.Secret{}
			onboardingSecret.Name = localStorageConsumer.Status.OnboardingTicketSecret.Name
			onboardingSecret.Namespace = storagecluster.Namespace
			if err := r.Get(r.ctx, client.ObjectKeyFromObject(onboardingSecret), onboardingSecret); err != nil {
				return fmt.Errorf("failed to get onboarding secret %s: %v", onboardingSecret.Name, err)
			} else if len(onboardingSecret.Data[defaults.OnboardingTokenKey]) == 0 {
				return fmt.Errorf("no 'onboarding-token' field found in onboarding secret %s", onboardingSecret.Name)
			}

			storageClient.Spec.OnboardingTicket = string(onboardingSecret.Data[defaults.OnboardingTokenKey])
		}
		// we could just use svcName:port however in-cluster traffic from "*.svc" is generally not proxied and
		// we using qualified name upto ".svc" makes connection not go through any proxies.
		storageClient.Spec.StorageProviderEndpoint = fmt.Sprintf(
			"%s:%d",
			util.DefaultProviderServerSAN(ocsProviderServerName, storagecluster.Namespace),
			ocsProviderServicePort,
		)

		// mTLS: present the generated client cert and verify the provider server against its
		// service-CA bundle and expected SAN (the provider service DNS name).
		storageClient.Spec.ClientCertSecret.Name = defaults.LocalStorageClientCertSecret
		storageClient.Spec.ServerSAN = util.DefaultProviderServerSAN(ocsProviderServerName, storagecluster.Namespace)
		storageClient.Spec.ServerCAConfigMap = corev1.ConfigMapKeySelector{
			LocalObjectReference: corev1.LocalObjectReference{Name: defaults.ProviderServerCAConfigMap},
			Key:                  openShiftServiceCASecretKey,
		}

		cephNWAnnotationValue, err := getCephNetworkAnnotationValue(storagecluster.Spec.Network, storagecluster.Namespace)
		if err != nil {
			return fmt.Errorf("failed to get Ceph network annotation value: %v", err)
		}
		if cephNWAnnotationValue != "" {
			util.AddAnnotation(storageClient, cniNetworksAnnotationKey, cephNWAnnotationValue)
		}

		controllerutil.AddFinalizer(storageClient, internalComponentFinalizer)

		return nil
	})
	if err != nil {
		r.Log.Error(err, "Failed to create local StorageClient CR")
		return reconcile.Result{}, nil
	}

	return reconcile.Result{}, nil
}

func (s *storageClient) ensureDeleted(r *StorageClusterReconciler, storagecluster *ocsv1.StorageCluster) (reconcile.Result, error) {
	storageClient := &ocsclientv1a1.StorageClient{}
	storageClient.Name = storagecluster.Name
	if err := r.Get(r.ctx, client.ObjectKeyFromObject(storageClient), storageClient); client.IgnoreNotFound(err) != nil {
		return ctrl.Result{}, fmt.Errorf("failed to get storageclient %s: %v", storageClient.Name, err)
	} else if storageClient.UID == "" {
		return reconcile.Result{}, nil
	}

	if err := r.Delete(r.ctx, storageClient); err != nil {
		return reconcile.Result{}, fmt.Errorf("failed to delete storageclient %s: %v", storageClient.Name, err)
	}

	if controllerutil.RemoveFinalizer(storageClient, internalComponentFinalizer) {
		r.Log.Info("Removing finalizer from StorageClient.", "StorageClient:", storageClient.Name, " Finalizer:", internalComponentFinalizer)
		if err := r.Update(r.ctx, storageClient); err != nil {
			r.Log.Info("Failed to remove finalizer from StorageClient.", "StorageClient:", storageClient.Name, " Finalizer:", internalComponentFinalizer)
			return reconcile.Result{}, fmt.Errorf("failed to remove finalizer from StorageClient: %v", err)
		}
	}
	return reconcile.Result{}, nil
}

func (s *storageClient) updateClientConfigMap(r *StorageClusterReconciler, storagecluster *ocsv1.StorageCluster) error {
	clientConfig := &corev1.ConfigMap{}
	clientConfig.Name = ocsClientConfigMapName
	clientConfig.Namespace = storagecluster.Namespace

	if err := r.Get(r.ctx, client.ObjectKeyFromObject(clientConfig), clientConfig); err != nil {
		r.Log.Error(err, "failed to get ocs client configmap")
		return err
	}

	existingData := maps.Clone(clientConfig.Data)
	if clientConfig.Data == nil {
		clientConfig.Data = map[string]string{}
	}
	clientConfig.Data[manageNoobaaSubKey] = strconv.FormatBool(false)
	clientConfig.Data[disableVersionChecksKey] = strconv.FormatBool(true)
	clientConfig.Data[disableInstallPlanAutoApprovalKey] = strconv.FormatBool(true)
	clientConfig.Data[disableS3EndpointProxyKey] = strconv.FormatBool(true)
	if profile := strings.ToLower(storagecluster.Spec.ResourceProfile); profile != "" {
		clientConfig.Data[resourceProfileKey] = profile
	} else {
		delete(clientConfig.Data, resourceProfileKey)
	}

	if !maps.Equal(clientConfig.Data, existingData) {
		if err := r.Update(r.ctx, clientConfig); err != nil {
			r.Log.Error(err, "failed to update client operator's configmap data")
			return err
		}
	}

	return nil
}

// getCephNetworkAnnotationValue returns the network annotation value for the given StorageCluster NetworkSpec.
func getCephNetworkAnnotationValue(cephNetworkSpec *rookCephv1.NetworkSpec, scNamespace string) (string, error) {
	if cephNetworkSpec == nil {
		return "", nil // cannot be multus if no network spec
	}
	if !cephNetworkSpec.IsMultus() {
		return "", nil // if not multus, no annotation to add
	}
	if len(cephNetworkSpec.Selectors) == 0 {
		return "", fmt.Errorf("invalid ceph network spec")
	}

	networkSelectionElement, err := cephNetworkSpec.GetNetworkSelection(scNamespace, rookCephv1.CephNetworkType("public"))
	if err != nil {
		return "", fmt.Errorf("failed to get network selection element: %v", err)
	}
	if networkSelectionElement == nil {
		return "", nil // annotation only needed for clusters w/ multus public net selected
	}

	nwAnnotation, err := rookCephv1.NetworkSelectionsToAnnotationValue(networkSelectionElement)
	if err != nil {
		return "", err
	}
	return nwAnnotation, nil
}
