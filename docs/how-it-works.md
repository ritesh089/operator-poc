# MyApp Operator — How It Works

## What Is This Operator?

The MyApp operator lets you manage your application deployments on Kubernetes using a single, declarative YAML file called a **Custom Resource (CR)**. Instead of manually creating and maintaining separate Kubernetes Deployments, ConfigMaps, and Services, you describe your desired state in one `MyApp` resource and the operator does the rest.

```
┌─────────────────────────────────────────────────────────────────┐
│  You write ONE file:                                            │
│                                                                 │
│    MyApp CR (sample-app)                                        │
│    ├── image: myapp-placeholder:latest                          │
│    ├── replicas: 2                                              │
│    ├── nats/redis config                                        │
│    ├── appConfig (logLevel, featureFlags, settings)             │
│    └── env (free-form key-value pairs)                          │
│                                                                 │
│  The operator automatically creates & manages THREE resources:  │
│                                                                 │
│    ┌──────────────┐  ┌──────────────┐  ┌──────────────┐        │
│    │  ConfigMap    │  │  Deployment  │  │   Service    │        │
│    │  sample-app-  │  │  sample-app  │  │  sample-app  │        │
│    │  config       │  │  (2 pods)    │  │  (ClusterIP) │        │
│    └──────────────┘  └──────────────┘  └──────────────┘        │
└─────────────────────────────────────────────────────────────────┘
```

---

## The CRD: What You Can Configure

The **Custom Resource Definition (CRD)** defines the schema — what fields you can set. Here is every field and what it controls:

```yaml
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: sample-app          # Each MyApp CR is an independent app instance
spec:
  # --- Core deployment settings ---
  image: myapp-placeholder:latest   # Container image to run
  replicas: 2                       # Number of pods (default: 1)
  port: 8080                        # App listen port (default: 8080)

  # --- External service connections ---
  nats:
    host: nats.default.svc.cluster.local
    port: 4222                      # default: 4222
  redis:
    host: redis-master.default.svc.cluster.local
    port: 6379                      # default: 6379

  # --- Structured app configuration ---
  appConfig:
    logLevel: debug                 # → env var LOG_LEVEL=debug
    featureFlags:                   # → env var FEATURE_FLAGS=FEATURE_X,FEATURE_Y
      - FEATURE_X
      - FEATURE_Y
    settings:                       # → env vars APP_TIMEOUT=30s, APP_MAXRETRIES=3
      timeout: "30s"
      maxRetries: "3"

  # --- Free-form environment variables ---
  env:                              # → env vars exactly as written
    ENVIRONMENT: staging
    CUSTOM_GREETING: "Hello from MyApp operator!"

  # --- Kubernetes Service settings ---
  service:
    type: ClusterIP                 # ClusterIP | NodePort | LoadBalancer
    port: 80                        # Service port (default: 80)
```

### How CRD Fields Map to Kubernetes Resources

| CRD Field | Target Resource | What Changes |
|-----------|----------------|--------------|
| `spec.image` | Deployment | Container image |
| `spec.replicas` | Deployment | Pod count |
| `spec.port` | Deployment + Service | Container port + targetPort |
| `spec.nats.*` | ConfigMap | `NATS_HOST`, `NATS_PORT` env vars |
| `spec.redis.*` | ConfigMap | `REDIS_HOST`, `REDIS_PORT` env vars |
| `spec.appConfig.logLevel` | ConfigMap | `LOG_LEVEL` env var |
| `spec.appConfig.featureFlags` | ConfigMap | `FEATURE_FLAGS` env var (comma-separated) |
| `spec.appConfig.settings` | ConfigMap | `APP_<KEY>` env vars |
| `spec.env` | ConfigMap | Env vars injected as-is (highest precedence) |
| `spec.service.type` | Service | Service type |
| `spec.service.port` | Service | Service listening port |

---

## How One CR Becomes Three Resources

When you `kubectl apply` a MyApp CR, the operator's reconciler runs and creates/updates three child resources:

```
MyApp CR "sample-app"
    │
    ├──► ConfigMap "sample-app-config"
    │       All env vars merged from nats + redis + appConfig + env
    │       Pods read these via envFrom
    │
    ├──► Deployment "sample-app"
    │       Runs spec.image with spec.replicas pods
    │       Mounts the ConfigMap as environment variables
    │       Has a /healthz readiness probe
    │
    └──► Service "sample-app"
            Routes traffic to the Deployment pods
            Exposes on spec.service.port → spec.port
```

All three resources have an **OwnerReference** pointing back to the MyApp CR. This means:
- Kubernetes knows these resources "belong to" the MyApp
- If you delete the MyApp CR, all three child resources are automatically garbage collected
- The operator watches these owned resources for changes (more on this below)

---

## Multiple Apps = Multiple Independent Instances

Each MyApp CR is a fully independent instance. You can run many apps side by side:

```yaml
# App 1: Production API
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: api-prod
  namespace: production
spec:
  image: mycompany/api:v2.1.0
  replicas: 5
  env:
    ENVIRONMENT: production
    LOG_LEVEL: warn
  nats:
    host: nats.production.svc.cluster.local
  redis:
    host: redis.production.svc.cluster.local
---
# App 2: Staging API
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: api-staging
  namespace: staging
spec:
  image: mycompany/api:v2.2.0-rc1
  replicas: 1
  env:
    ENVIRONMENT: staging
    LOG_LEVEL: debug
  nats:
    host: nats.staging.svc.cluster.local
  redis:
    host: redis.staging.svc.cluster.local
```

Each gets its own independent set of ConfigMap + Deployment + Service. Changing one has zero effect on the other.

---

## When Does the Operator Trigger Reconciliation?

The operator runs a **control loop** — it doesn't poll on a timer. It reacts to events. Here are all the triggers:

### Trigger 1: MyApp CR Changes (the primary trigger)

Any change to a MyApp resource triggers reconciliation:

```bash
# Any of these will trigger the reconciler:
kubectl apply -f myapp.yaml          # Create or update
kubectl patch myapp sample-app --type merge -p '{"spec":{"replicas":3}}'
kubectl edit myapp sample-app
kubectl delete myapp sample-app
```

**What happens:** The operator compares your desired state (the CR) against the actual state (the child resources) and makes them match.

### Trigger 2: Child Resource Changes (drift correction)

Because the controller is registered with `.Owns(&Deployment{})`, `.Owns(&ConfigMap{})`, and `.Owns(&Service{})`, it also watches those resources. If someone manually modifies or deletes a child resource, the operator detects it and reconciles:

```bash
# Someone manually deletes the deployment:
kubectl delete deployment sample-app

# The operator immediately detects this (via the Owns watch) and
# re-creates the deployment to match the MyApp spec.

# Someone manually scales the deployment:
kubectl scale deployment sample-app --replicas=10

# The operator detects the drift and scales it back to match
# spec.replicas in the MyApp CR.
```

This is **self-healing** — the operator continuously enforces the desired state.

### Trigger 3: Operator Restart

When the operator process starts (or restarts), it lists all MyApp resources and reconciles each one. This ensures the cluster state matches even if events were missed while the operator was down.

### What Does NOT Trigger Reconciliation

- Changes to unrelated resources (other Deployments, other ConfigMaps)
- Changes to NATS or Redis themselves (the operator only manages its own child resources)
- Time-based polling (there is no timer; it's purely event-driven)

---

## The Reconciliation Flow (Step by Step)

Here is exactly what happens every time the `Reconcile()` function runs:

```
Event received (CR change, child resource change, etc.)
    │
    ▼
1. Fetch the MyApp CR from the API server
    │  If not found (deleted) → stop, return. Garbage collection
    │  handles cleaning up child resources via OwnerReferences.
    ▼
2. Reconcile ConfigMap ("sample-app-config")
    │  Uses CreateOrUpdate — creates if missing, updates if different.
    │  Merges: nats + redis + appConfig + env → ConfigMap.Data
    │  Sets OwnerReference → MyApp CR
    ▼
3. Reconcile Deployment ("sample-app")
    │  Uses CreateOrUpdate — creates if missing, updates if different.
    │  Sets image, replicas, port, envFrom (ConfigMap), readiness probe.
    │  Sets OwnerReference → MyApp CR
    ▼
4. Reconcile Service ("sample-app")
    │  Uses CreateOrUpdate — creates if missing, updates if different.
    │  Sets service type, port, selector labels.
    │  Sets OwnerReference → MyApp CR
    ▼
5. Update MyApp Status
    │  Reads Deployment.status.availableReplicas
    │  Sets the "Available" condition (True/False)
    │  Writes back to MyApp.status
    ▼
Done. Operator waits for next event.
```

The key function is `controllerutil.CreateOrUpdate` — it's **idempotent**. If the resource already exists and matches the desired state, it does nothing. If it differs, it updates it. If it's missing, it creates it. This means reconciliation is safe to run any number of times.

---

## Common Operations and What Happens

### Change the log level

```bash
kubectl patch myapp sample-app --type merge -p '{"spec":{"appConfig":{"logLevel":"warn"}}}'
```

**What happens:**
1. Operator detects MyApp change
2. Updates ConfigMap `sample-app-config` with `LOG_LEVEL=warn`
3. Deployment sees ConfigMap changed → Kubernetes rolls pods (note: envFrom updates require pod restart — the new pods pick up the new value)

### Add a new environment variable

```bash
kubectl patch myapp sample-app --type merge -p '{"spec":{"env":{"NEW_VAR":"hello"}}}'
```

**What happens:**
1. Operator updates ConfigMap with the new key
2. New/restarted pods will have `NEW_VAR=hello` in their environment

### Scale replicas

```bash
kubectl patch myapp sample-app --type merge -p '{"spec":{"replicas":5}}'
```

**What happens:**
1. Operator updates Deployment replicas from 2 → 5
2. Kubernetes scheduler creates 3 new pods
3. Operator updates `MyApp.status.availableReplicas` as pods become ready

### Change the image (deploy a new version)

```bash
kubectl patch myapp sample-app --type merge -p '{"spec":{"image":"myapp:v2.0.0"}}'
```

**What happens:**
1. Operator updates Deployment with new image
2. Kubernetes performs a rolling update (old pods replaced by new pods)
3. Status updates as new pods become available

### Delete the app

```bash
kubectl delete myapp sample-app
```

**What happens:**
1. Kubernetes garbage collector deletes all owned resources (ConfigMap, Deployment, Service) because of the OwnerReferences
2. All pods are terminated
3. The app is fully cleaned up

---

## Checking Status

```bash
# Quick overview
kubectl get myapps
# NAME         IMAGE                      REPLICAS   AVAILABLE
# sample-app   myapp-placeholder:latest   2          2

# Detailed status with conditions
kubectl describe myapp sample-app

# Check the ConfigMap to see what env vars are being injected
kubectl get configmap sample-app-config -o yaml
```

---

## Architecture Summary

```
┌──────────────────────────────────────────────────────────────┐
│                    Kubernetes API Server                      │
│                                                              │
│  Stores: MyApp CRs, Deployments, ConfigMaps, Services       │
└──────────────┬──────────────────────────────┬────────────────┘
               │ watches                      │ watches
               ▼                              ▼
┌──────────────────────┐        ┌─────────────────────────────┐
│   MyApp Operator     │        │   Kubernetes Controllers    │
│                      │        │   (built-in)                │
│  Watches:            │        │                             │
│  - MyApp CRs         │        │  - Deployment controller    │
│  - Owned Deployments │        │  - ReplicaSet controller    │
│  - Owned ConfigMaps  │        │  - Service controller       │
│  - Owned Services    │        │  - Garbage collector        │
│                      │        │                             │
│  Creates/Updates:    │        │  Manages pods, networking,  │
│  - ConfigMap         │        │  cleanup of owned resources │
│  - Deployment        │        │                             │
│  - Service           │        │                             │
│  - MyApp.status      │        │                             │
└──────────────────────┘        └─────────────────────────────┘
```

The operator bridges the gap between your **high-level intent** (the MyApp CR) and the **low-level Kubernetes resources** needed to run the app. You declare what you want; the operator figures out how to make it happen and keeps it that way.

---

## Adopting Existing Deployments

If you already have Deployments, Services, and ConfigMaps running in your cluster, you can bring them under operator management. This section explains how to extract the metadata you need and the two migration strategies available.

### Understanding the Naming Contract

The operator uses a strict naming convention based on the MyApp CR name:

```
MyApp CR name: "payment-api"
    │
    ├──► Deployment:  "payment-api"          (same name)
    ├──► ConfigMap:   "payment-api-config"   (name + "-config")
    └──► Service:     "payment-api"          (same name)
```

The operator also enforces these exact labels on the Deployment's pod selector:

```yaml
app.kubernetes.io/name:       myapp
app.kubernetes.io/instance:   <CR-name>
app.kubernetes.io/managed-by: myapp-operator
```

This matters because **Deployment `.spec.selector` is immutable** — Kubernetes does not allow changing it after creation. If your existing Deployment has different selector labels (e.g., `app: payment-api`), the operator cannot update the selector in place.

### Step 1: Extract Metadata from Existing Resources

Before creating a MyApp CR, you need to gather information from your existing resources. Here are the exact commands:

#### Get Deployment details

```bash
# Replace "my-existing-app" and "default" with your deployment name and namespace
DEPLOY_NAME="my-existing-app"
NAMESPACE="default"

# Image
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.template.spec.containers[0].image}'

# Replicas
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.replicas}'

# Container port
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.template.spec.containers[0].ports[0].containerPort}'

# Current label selector (important — check if it matches the operator's expected labels)
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.selector.matchLabels}'

# All environment variables (inline env)
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.template.spec.containers[0].env[*]}' | python3 -m json.tool

# ConfigMap references (envFrom)
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.template.spec.containers[0].envFrom[*]}'
```

#### Get Service details

```bash
SVC_NAME="my-existing-app"

# Service type
kubectl get svc $SVC_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.type}'

# Service port
kubectl get svc $SVC_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.ports[0].port}'

# Target port
kubectl get svc $SVC_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.ports[0].targetPort}'

# Selector labels (what pods the service routes to)
kubectl get svc $SVC_NAME -n $NAMESPACE \
  -o jsonpath='{.spec.selector}'
```

#### Get ConfigMap data (if one exists)

```bash
CM_NAME="my-existing-app-config"

# All key-value pairs
kubectl get configmap $CM_NAME -n $NAMESPACE -o yaml
```

#### One-command full dump

```bash
# Dump everything you need into a single summary
DEPLOY_NAME="my-existing-app"
NAMESPACE="default"

echo "=== DEPLOYMENT ==="
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE -o yaml | \
  grep -A2 'image:\|replicas:\|containerPort:\|matchLabels:'

echo ""
echo "=== SERVICE ==="
kubectl get svc $DEPLOY_NAME -n $NAMESPACE -o yaml 2>/dev/null | \
  grep -A2 'type:\|port:\|targetPort:\|selector:'

echo ""
echo "=== ENV VARS ==="
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{range .spec.template.spec.containers[0].env[*]}{.name}={.value}{"\n"}{end}'

echo ""
echo "=== CONFIGMAP REFS ==="
kubectl get deployment $DEPLOY_NAME -n $NAMESPACE \
  -o jsonpath='{range .spec.template.spec.containers[0].envFrom[*]}{.configMapRef.name}{"\n"}{end}'
```

### Step 2: Choose Your Migration Strategy

There are two paths depending on whether your existing Deployment's label selector matches what the operator expects.

---

### Strategy A: Side-by-Side Migration (Recommended)

**Use when:** Your existing Deployment has different labels than the operator expects (this is almost always the case). This is the safest approach — zero downtime, easy rollback.

```
BEFORE                              AFTER
──────                              ─────
Deployment "payment-api"            MyApp CR "payment-api-v2"
  labels: {app: payment-api}            │
  3 replicas                            ├── Deployment "payment-api-v2"
Service "payment-api"                   │     labels: {operator labels}
  selector: {app: payment-api}          │     3 replicas
                                        ├── ConfigMap "payment-api-v2-config"
                                        └── Service "payment-api-v2"

Then: update ingress/DNS to point to the new Service,
      delete old Deployment + Service.
```

**Step by step:**

```bash
# 1. Gather metadata (using commands from Step 1 above)
#    Let's say your existing app has:
#      image: mycompany/payment-api:v1.5.0
#      replicas: 3
#      port: 8080
#      service type: ClusterIP, port: 80
#      env vars: DATABASE_URL=..., LOG_LEVEL=info

# 2. Create the MyApp CR (use a new name to avoid conflicts)
cat <<EOF | kubectl apply -f -
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: payment-api-v2
  namespace: default
spec:
  image: mycompany/payment-api:v1.5.0
  replicas: 3
  port: 8080
  nats:
    host: nats.default.svc.cluster.local
    port: 4222
  redis:
    host: redis-master.default.svc.cluster.local
    port: 6379
  env:
    DATABASE_URL: "postgres://db:5432/payments"
    LOG_LEVEL: info
  service:
    type: ClusterIP
    port: 80
EOF

# 3. Wait for operator to create resources and pods to be ready
kubectl get myapp payment-api-v2 -w

# 4. Verify the new deployment works
kubectl port-forward svc/payment-api-v2 8080:80
curl localhost:8080        # test it

# 5. Switch traffic: update your Ingress / Gateway / DNS to point to
#    the new service "payment-api-v2" instead of "payment-api"

# 6. Once traffic is flowing to the new service, delete the old resources
kubectl delete deployment payment-api
kubectl delete service payment-api
kubectl delete configmap payment-api-config  # if it existed

# 7. (Optional) If you want to keep the original name, you can delete
#    the MyApp CR and recreate it with the original name:
kubectl delete myapp payment-api-v2
cat <<EOF | kubectl apply -f -
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: payment-api
  namespace: default
spec:
  image: mycompany/payment-api:v1.5.0
  # ... same spec as above ...
EOF
```

**Rollback:** If anything goes wrong, your old Deployment is still running. Just point traffic back.

---

### Strategy B: In-Place Adoption (Advanced)

**Use when:** Your existing Deployment already has (or you can change to) the operator's expected labels, AND the resource names match the naming convention. This is more complex and requires a brief disruption.

**The problem:** Deployment `.spec.selector` is immutable. You cannot change `{app: payment-api}` to `{app.kubernetes.io/instance: payment-api}` on a live Deployment. You must delete and recreate the Deployment.

```bash
# 1. Confirm your existing resource names match the convention:
#    Deployment:  "payment-api"       ← must match MyApp CR name
#    ConfigMap:   "payment-api-config" ← must be CR name + "-config"
#    Service:     "payment-api"       ← must match MyApp CR name

# 2. Delete the existing Deployment (this causes brief downtime!)
#    Keep the Service for now — the operator will update it in place.
kubectl delete deployment payment-api

#    If your existing ConfigMap name doesn't match "<name>-config",
#    delete it too — the operator will create the right one.
kubectl delete configmap payment-api-env  # old name

# 3. Immediately create the MyApp CR
cat <<EOF | kubectl apply -f -
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: payment-api
  namespace: default
spec:
  image: mycompany/payment-api:v1.5.0
  replicas: 3
  port: 8080
  nats:
    host: nats.default.svc.cluster.local
  redis:
    host: redis-master.default.svc.cluster.local
  env:
    DATABASE_URL: "postgres://db:5432/payments"
  service:
    type: ClusterIP
    port: 80
EOF

# 4. The operator immediately:
#    - Creates Deployment "payment-api" (with operator labels)
#    - Creates ConfigMap "payment-api-config"
#    - Updates Service "payment-api" (adds OwnerReference + operator labels)
#
#    The Service is updated in place — its name/port don't change,
#    so Ingress/DNS pointing to it still works. But the selector
#    labels change, so traffic routes to the new operator-managed pods.

# 5. Verify
kubectl get myapp payment-api
kubectl get deployment payment-api -o jsonpath='{.metadata.ownerReferences}'
# Should show the MyApp CR as owner
```

**Downtime window:** From step 2 (delete Deployment) to step 4 (operator creates new pods and they pass readiness checks). Typically 30-60 seconds.

---

### Where to Put Existing Env Vars

When migrating, you need to decide where each existing environment variable goes in the MyApp spec. Use this mapping:

```
┌──────────────────────────────────────────────────────────────────┐
│  EXISTING ENV VAR                  WHERE TO PUT IT IN MyApp CR   │
│                                                                  │
│  NATS_HOST, NATS_PORT         →   spec.nats.host, spec.nats.port│
│  REDIS_HOST, REDIS_PORT       →   spec.redis.host, spec.redis.port│
│                                                                  │
│  LOG_LEVEL                    →   spec.appConfig.logLevel        │
│  FEATURE_FLAGS (comma list)   →   spec.appConfig.featureFlags[]  │
│                                                                  │
│  Anything you want as APP_*   →   spec.appConfig.settings{}      │
│  e.g. timeout → APP_TIMEOUT       e.g. settings.timeout: "30s"  │
│                                                                  │
│  Everything else              →   spec.env{}                     │
│  (DATABASE_URL, API_KEY, etc)     (passed through as-is)         │
└──────────────────────────────────────────────────────────────────┘
```

**Example:** An existing deployment with these env vars:

```bash
# Existing env vars (from kubectl)
NATS_HOST=nats.prod.svc.cluster.local
NATS_PORT=4222
REDIS_HOST=redis.prod.svc.cluster.local
REDIS_PORT=6379
LOG_LEVEL=info
FEATURE_FLAGS=NEW_UI,DARK_MODE
DATABASE_URL=postgres://db:5432/app
API_KEY=sk-abc123
TIMEOUT=30s
MAX_RETRIES=3
```

Becomes this MyApp CR:

```yaml
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: my-app
spec:
  image: mycompany/app:v1.0.0
  replicas: 3
  port: 8080
  nats:
    host: nats.prod.svc.cluster.local     # was NATS_HOST
    port: 4222                             # was NATS_PORT
  redis:
    host: redis.prod.svc.cluster.local     # was REDIS_HOST
    port: 6379                             # was REDIS_PORT
  appConfig:
    logLevel: info                         # was LOG_LEVEL
    featureFlags:                          # was FEATURE_FLAGS
      - NEW_UI
      - DARK_MODE
    settings:                              # become APP_TIMEOUT, APP_MAX_RETRIES
      TIMEOUT: "30s"
      MAX_RETRIES: "3"
  env:                                     # everything else, passed as-is
    DATABASE_URL: "postgres://db:5432/app"
    API_KEY: "sk-abc123"
  service:
    type: ClusterIP
    port: 80
```

### Adopting Multiple Existing Apps at Once

If you have many apps to migrate, the side-by-side approach scales well. You can create all MyApp CRs at once and cut over traffic one service at a time:

```bash
# Generate a MyApp CR for each existing deployment
for DEPLOY in api-gateway payment-svc notification-svc; do
  IMAGE=$(kubectl get deploy $DEPLOY -o jsonpath='{.spec.template.spec.containers[0].image}')
  REPLICAS=$(kubectl get deploy $DEPLOY -o jsonpath='{.spec.replicas}')
  PORT=$(kubectl get deploy $DEPLOY -o jsonpath='{.spec.template.spec.containers[0].ports[0].containerPort}')

  cat <<EOF > "${DEPLOY}-myapp.yaml"
apiVersion: apps.myapp.io/v1alpha1
kind: MyApp
metadata:
  name: ${DEPLOY}-managed
spec:
  image: ${IMAGE}
  replicas: ${REPLICAS}
  port: ${PORT:-8080}
  nats:
    host: nats.default.svc.cluster.local
  redis:
    host: redis-master.default.svc.cluster.local
  env: {}         # ← fill in from: kubectl get deploy $DEPLOY -o jsonpath='{...env...}'
  service:
    type: ClusterIP
    port: 80
EOF

  echo "Generated ${DEPLOY}-myapp.yaml — review and fill in env vars"
done
```

Then review each generated file, fill in the env vars, and apply:

```bash
kubectl apply -f api-gateway-myapp.yaml
kubectl apply -f payment-svc-myapp.yaml
kubectl apply -f notification-svc-myapp.yaml
```

### Important Warnings

| Warning | Detail |
|---------|--------|
| **OwnerReference = lifecycle coupling** | Once the operator adds an OwnerReference to a resource, deleting the MyApp CR deletes that resource too. Make sure you're ready for the operator to own the lifecycle. |
| **Selector immutability** | You cannot update a Deployment's `.spec.selector` in place. If labels don't match, you must delete and recreate (Strategy B) or go side-by-side (Strategy A). |
| **ConfigMap naming** | The operator expects `<name>-config`. If your existing ConfigMap has a different name, the operator creates a new one and the old one becomes orphaned. Clean it up manually. |
| **Single container only** | The operator manages one container per pod. If your existing Deployment has sidecars, init containers, or multiple containers, those will be lost when the operator takes over. You'd need to extend the CRD to support those. |
| **envFrom replaces env** | The operator uses `envFrom` (ConfigMap injection), not individual `env` entries. All env vars come from the ConfigMap. If your app uses Secrets, downward API, or fieldRef env vars, those need to be handled separately. |
| **No rolling back to manual** | To stop managing a resource with the operator, remove the OwnerReference from the child resources first, then delete the MyApp CR. Otherwise deletion cascades. See "Detaching from the operator" below. |

### Detaching a Resource from the Operator

If you later want to stop managing an app with the operator without deleting it:

```bash
# 1. Remove the OwnerReference from each child resource
#    This prevents garbage collection when the CR is deleted.
kubectl patch deployment payment-api --type json \
  -p '[{"op": "remove", "path": "/metadata/ownerReferences"}]'

kubectl patch service payment-api --type json \
  -p '[{"op": "remove", "path": "/metadata/ownerReferences"}]'

kubectl patch configmap payment-api-config --type json \
  -p '[{"op": "remove", "path": "/metadata/ownerReferences"}]'

# 2. Now safely delete the MyApp CR — child resources survive
kubectl delete myapp payment-api

# 3. The Deployment, Service, and ConfigMap remain but are no longer
#    managed by the operator. They're back to being manual resources.
#    Note: the labels will still say "managed-by: myapp-operator" —
#    update those manually if it matters to you.
```
