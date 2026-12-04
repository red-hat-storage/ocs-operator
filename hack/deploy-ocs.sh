#!/usr/bin/env bash
set -euxo pipefail
source hack/common.sh

repo_root=$(git rev-parse --show-toplevel)
registry=ocs-local

export IMAGE_BUILD_CMD="sudo -n podman"

make -C "$repo_root" ocs-operator ocs-metrics-exporter operator-sdk
ocs_image_digest=$(sudo -n podman image inspect --format '{{.Digest}}' "$OPERATOR_FULL_IMAGE_NAME")
export OCS_IMAGE="${IMAGE_REGISTRY}/${REGISTRY_NAMESPACE}/${OPERATOR_IMAGE_NAME}@${ocs_image_digest}"
ocs_metrics_digest=$(sudo -n podman image inspect --format '{{.Digest}}' "$METRICS_EXPORTER_FULL_IMAGE_NAME")
export OCS_METRICS_EXPORTER_IMAGE="${IMAGE_REGISTRY}/${REGISTRY_NAMESPACE}/${METRICS_EXPORTER_IMAGE_NAME}@${ocs_metrics_digest}"

sudo -n podman run -d --name $registry --restart=unless-stopped --network podman -v $registry:/var/lib/registry docker.io/library/registry:3
registry_ip="$(sudo -n podman inspect --format '{{.NetworkSettings.Networks.podman.IPAddress}}' "$registry")"
export BUNDLE_FULL_IMAGE_NAME="${registry_ip}:5000/${REGISTRY_NAMESPACE}/${OPERATOR_BUNDLE_IMAGE_NAME}:${IMAGE_TAG}"
make -C "$repo_root" operator-bundle
# push the csv pointing ocs-operator and ocs-metrics-exporter digests to local registry in the bundle
# actual images can stay local because mt mounts the global container path and above built image are directly available
sudo -n podman push --tls-verify=false "$BUNDLE_FULL_IMAGE_NAME"

# allows cri-o to pull from local-registry running over http
registry_conf=$(mktemp)
cat > "$registry_conf" <<EOF
# mount to /etc/containers/registries.conf.d/99-local-registry.conf
[[registry]]
location = "${registry_ip}:5000"
insecure = true
EOF

curl -fsSL https://mt.thoughtexpo.com/install.sh | VERSION=0.1.1 sh
mt ops sudoers create
mt cluster create --mount "$registry_conf:/etc/containers/registries.conf.d/99-local-registry.conf:ro"

KUBECONFIG=$(mktemp)
export KUBECONFIG
mt cluster kubeconfig > "$KUBECONFIG"

# these resources should be kept in sync with hack/install-ocs-operator.sh script
cat <<EOF | kubectl apply --server-side -f -
apiVersion: v1
kind: Namespace
metadata:
  creationTimestamp: null
  name: ${INSTALL_NAMESPACE}
spec: {}
status: {}
EOF

cat <<EOF | kubectl apply --server-side -f -
apiVersion: operators.coreos.com/v1alpha2
kind: OperatorGroup
metadata:
  name: ${INSTALL_NAMESPACE}
  namespace: ${INSTALL_NAMESPACE}
spec:
  targetNamespaces:
    - ${INSTALL_NAMESPACE}
EOF

cat <<EOF | kubectl apply --server-side -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: ocs-operator-config
  namespace: ${INSTALL_NAMESPACE}
data:
  ROOK_CURRENT_NAMESPACE_ONLY: "true"
  ROOK_CSI_DISABLE_DRIVER: "true"
EOF

"$OPERATOR_SDK" run bundle "$ROOK_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$NOOBAA_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$OCS_TLS_PROFILE_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$CSI_ADDONS_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$CEPH_CSI_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$RECIPE_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$SNAPSHOT_CONTROLLER_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"

# Patch the ConfigMap in the background because an empty ConfigMap is initially created by the OLM as it is part of the ocs-client-operator bundle.
# Patching is done in the background to ensure that it happens immediately after creation, preventing the operator from running with the default
# configuration and approving the install plans.
# We cannot create the ConfigMap early in the process because OLM overwrites it with an empty one later in the cycle.
patch_ocs_client_operator_config_configmap() {
    set +x
    while true; do
        if kubectl get cm ocs-client-operator-config -n openshift-storage >/dev/null 2>&1; then
            kubectl patch cm ocs-client-operator-config -n openshift-storage --type merge -p '{"data":{"disableInstallPlanAutoApproval":"true"}}' >/dev/null 2>&1 || true
        fi
        sleep 2
    done
}
patch_ocs_client_operator_config_configmap &
bg_pid=$!
stop_configmap_patcher() {
    local pid=${bg_pid:-}
    [[ -n "$pid" ]] || return 0

    if kill -0 "$pid" 2>/dev/null &&
        ! kill "$pid" 2>/dev/null &&
        kill -0 "$pid" 2>/dev/null; then
        return 1
    fi

    bg_pid=
    wait "$pid" || [[ $? -eq 143 ]]
}
trap stop_configmap_patcher EXIT

mt addon odf modules load
mt addon odf install --shims --version "$VERSION" --channel "stable-${VERSION%.*}"

"$OPERATOR_SDK" run bundle "$OCS_CLIENT_BUNDLE_FULL_IMAGE_NAME" --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
"$OPERATOR_SDK" run bundle "$BUNDLE_FULL_IMAGE_NAME" --use-http --timeout=10m --security-context-config restricted -n "$INSTALL_NAMESPACE"
stop_configmap_patcher

kubectl config set-context --namespace "$INSTALL_NAMESPACE" --current
# supplying --skip-storagecluster to this commands creates all the supporting resources except StorageCluster
mt addon odf configure
kubectl wait storagecluster ocs-storagecluster --for=create --timeout=120s
kubectl get storagecluster ocs-storagecluster -oyaml
kubectl wait storagecluster ocs-storagecluster --for='jsonpath={.status.phase}=Ready' --timeout=10m
kubectl get storagecluster ocs-storagecluster -oyaml

app_name=ubi9-bk
echo "
---
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: $app_name
  namespace: default
  labels:
    app: ubi9-bk
spec:
  selector:
    matchLabels:
      app: ubi9-bk
  replicas: 1
  persistentVolumeClaimRetentionPolicy:
    whenDeleted: Delete
    whenScaled: Retain
  template:
    metadata:
      labels:
        app: ubi9-bk
        group: ubi9-bk
    spec:
      terminationGracePeriodSeconds: 2
      containers:
      - name: ubi9-bk
        image: registry.access.redhat.com/ubi9-micro:9.4
        command: ['/bin/bash', '-c']
        args:
        - |
          echo Old: ; head -c 10m /dev/xvda | md5sum;
          cat /dev/urandom | tr -dc '[:space:][:print:]' | head -c 10m > /dev/xvda;
          echo New: ; head -c 10m /dev/xvda | md5sum;
          touch /tmp/.done;
          tail -f /dev/null;
        startupProbe:
          exec:
            command:
            - ls
            - /tmp/.done
          # wait for 5 (poll) * 120 (consecutive failure) = 600s = 10 min
          periodSeconds: 5
          failureThreshold: 120
        volumeDevices:
        - name: rbd
          devicePath: /dev/xvda
  volumeClaimTemplates:
  - metadata:
      name: rbd
    spec:
      accessModes: [ 'ReadWriteMany' ]
      volumeMode: Block
      resources:
        requests:
          storage: 100Mi
      storageClassName: ocs-storagecluster-ceph-rbd
" | kubectl apply --server-side -f -
kubectl wait pod -ndefault ${app_name}-0 --for=create --timeout=60s
kubectl wait pod -ndefault ${app_name}-0 --for='jsonpath={.status.conditions[?(@.type=="Ready")].status}=True' --timeout=10m
mt ops resources

# cleanup
# kubectl delete -ndefault sts/${app_name}
# mt addon odf uninstall --attempt # uncomment to cleanup df
# mt cluster rm # uncomment to delete cluster
