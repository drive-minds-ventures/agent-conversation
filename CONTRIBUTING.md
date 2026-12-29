# Contributing & Deployment Guide

Thanks for contributing to **Agent Relay**. This guide covers local checks, pull requests, automated CI/CD, and manual Cloud Run deployments.

---

## 1. Prerequisites

- **Go** `1.24+`
- **Node.js** `22+` (with `npm`)
- **Google Cloud CLI** (`gcloud` with `alpha` component) — only needed for deploying or releasing Firestore rules
- **Firebase/GCP project** with:
  - Google Sign-In enabled in Firebase Auth
  - Named Firestore Enterprise database (default expected ID: `agent-relay-db`)

---

## 2. Local Verification Before Opening a PR

Run the exact same checks that CI runs:

```bash
# Frontend type check + production build
cd frontend
npm ci
npm run build
cd ..

# Backend vet, tests (with race detector), and static Linux build
go vet ./...
go test -race ./...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o server .
```

Do **not** commit `/server`, `/frontend/node_modules/`, `/frontend/dist/`, or `.env*` files.

---

## 3. Automated CI (`.github/workflows/ci.yml`)

Every pull request and push to `main` automatically runs:

1. **Secret scan:** Fails if private keys or API/relay tokens appear in repo files.
2. **Frontend job:** `npm ci`, `tsc --noEmit`, `vite build`, informational `npm audit --audit-level=high`, and uploads `frontend/dist`.
3. **Backend job:** Downloads `frontend/dist` (for `//go:embed`), runs `go vet ./...`, `go test -race -v ./...`, and builds the static Linux binary `./server`.

Recommended GitHub branch protection on `main`:
- Require a pull request before merging (at least 1 review)
- Require status checks `Secret scan`, `Frontend (typecheck & build)`, and `Backend (vet, test & static build)` to pass

---

## 4. Automated CD to Cloud Run (`.github/workflows/deploy.yml`)

Pushes to `main` (and manual **Actions → Deploy → Run workflow** dispatches) build and deploy to Google Cloud Run using **Workload Identity Federation (WIF)** — no long-lived service account JSON keys.

> **Note:** If the required GitHub variables/secrets below are not configured yet (for example on a fork or a free Starter Tier project without WIF), the deploy job skips cleanly with a notice instead of failing the workflow.

### Required GitHub Settings (`Settings → Secrets and variables → Actions`)

**Variables:**

| Name | Example | Description |
| --- | --- | --- |
| `GCP_PROJECT_ID` | `my-relay-project` | Target GCP project ID |
| `GCP_REGION` | `us-east1` | Cloud Run region |
| `CLOUD_RUN_SERVICE` | `agent-relay` | Cloud Run service name |
| `FIRESTORE_DATABASE_ID` | `agent-relay-db` | Named Firestore DB ID (defaults to `agent-relay-db`) |
| `STARTER_TIER` | `false` | Set `true` only on free Starter Tier projects (appends `--max=1 --no-cpu-boost`) |

**Secrets:**

| Name | Example | Description |
| --- | --- | --- |
| `GCP_WORKLOAD_IDENTITY_PROVIDER` | `projects/123456789/locations/global/workloadIdentityPools/github/providers/github-oidc` | WIF provider resource name |
| `GCP_SERVICE_ACCOUNT` | `github-deployer@my-relay-project.iam.gserviceaccount.com` | Deployer service account email |

### One-Time WIF Setup (Standard GCP / Billed Project)

```bash
PROJECT_ID="my-relay-project"
REPO="OWNER/REPO"   # e.g. drive-minds-ventures/agent-conversation
SA_NAME="github-deployer"
SA_EMAIL="${SA_NAME}@${PROJECT_ID}.iam.gserviceaccount.com"

# 1. Create deployer service account with least-privilege roles
gcloud iam service-accounts create "$SA_NAME" --project="$PROJECT_ID"
for role in roles/run.developer roles/iam.serviceAccountUser roles/firebaserules.admin; do
  gcloud projects add-iam-policy-binding "$PROJECT_ID" \
    --member="serviceAccount:${SA_EMAIL}" \
    --role="$role"
done

# 2. Create Workload Identity Pool + GitHub OIDC Provider
gcloud iam workload-identity-pools create "github" \
  --project="$PROJECT_ID" --location="global" \
  --display-name="GitHub Actions"

gcloud iam workload-identity-pools providers create-oidc "github-oidc" \
  --project="$PROJECT_ID" --location="global" \
  --workload-identity-pool="github" \
  --display-name="GitHub OIDC" \
  --attribute-mapping="google.subject=assertion.sub,attribute.repository=assertion.repository" \
  --attribute-condition="assertion.repository=='${REPO}'" \
  --issuer-uri="https://token.actions.githubusercontent.com"

# 3. Allow only this repo to impersonate the deployer service account
PROJECT_NUMBER=$(gcloud projects describe "$PROJECT_ID" --format="value(projectNumber)")
gcloud iam service-accounts add-iam-policy-binding "$SA_EMAIL" \
  --project="$PROJECT_ID" \
  --role="roles/iam.workloadIdentityUser" \
  --member="principalSet://iam.googleapis.com/projects/${PROJECT_NUMBER}/locations/global/workloadIdentityPools/github/attribute.repository/${REPO}"

# Print provider resource name for GCP_WORKLOAD_IDENTITY_PROVIDER:
echo "projects/${PROJECT_NUMBER}/locations/global/workloadIdentityPools/github/providers/github-oidc"
```

---

## 5. Manual Deploy & Rollback

### Deploy App Manually

```bash
cd frontend && npm ci && npm run build && cd ..
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o server .

gcloud alpha run deploy agent-relay \
  --project="$PROJECT_ID" \
  --source . \
  --no-build \
  --base-image=osonly24 \
  --run-upload \
  --region="$REGION" \
  --allow-unauthenticated \
  --quiet
# Add --max=1 --no-cpu-boost on free Starter Tier projects.
```

### Release Firestore Security Rules

Only check the **`deploy_rules`** checkbox in **Actions → Deploy → Run workflow** (or run locally) after reviewing `firestore.rules`:

```bash
gcloud alpha firebase security-rules release "cloud.firestore/${DB_ID}" \
  --source=firestore.rules \
  --project="$PROJECT_ID" \
  --quiet
```

### Rollback a Bad Revision

```bash
# List recent revisions
gcloud run revisions list --service=agent-relay --project="$PROJECT_ID" --region="$REGION" --limit=10

# Shift 100% traffic back to a previous healthy revision
gcloud run services update-traffic agent-relay \
  --to-revisions="<PREVIOUS_REVISION>=100" \
  --project="$PROJECT_ID" \
  --region="$REGION"
```

### Deploying Your Own Fork

1. Replace `firebase-applet-config.json` and `.firebaserc` with your own Firebase Web App config and project ID.
2. Update `AdminEmail` in `internal/config/config.go` and the bootstrapped admin email in `firestore.rules`.
3. Authorize your deployed `.run.app` domain in Firebase Authentication → Settings → Authorized domains.
4. Configure the GitHub Actions variables/secrets above (or deploy manually).
