# Deployment

Production is split between this repository and the separate `edge` repository.

This repository owns:

```
deploy/
  service.yaml    routing and health contract
  compose.yml     api + catchup + migrate
  env.example     required environment names
  infra/          Neon project and R2 bucket
```

`edge` owns the VM, reverse proxy, Cloudflare Tunnel, DNS, and the deploy engine.
It fetches `deploy/` at the commit SHA pinned in its `inventory.yaml`; it never
reads the rest of this repository.

## Removing the old stack

This change does not touch the previous VM, tunnel, Neon project, or R2 bucket.
They remain in the HCP Terraform `stash` workspace, which is separate from the
new `stash-app` and `edge` workspaces.

Because the old `stash.saphix.app` CNAME is more specific than the edge's
`*.saphix.app` wildcard, remove the old DNS record and tunnel before relying on
the edge, or the old VM keeps receiving that hostname.

To destroy the old stack, restore its Terraform configuration from git history,
then run `terraform destroy` with the old variables:

```sh
git checkout <commit-before-the-split> -- terraform
cd terraform
terraform init
terraform destroy -var-file=vars/production.tfvars
```

There are no users of the old deployment, so this can happen before or after the
first edge deploy.

## Images

CI publishes three images to GHCR on every push to `main`:

- `ghcr.io/hpcsc/stash-api`
- `ghcr.io/hpcsc/stash-catchup`
- `ghcr.io/hpcsc/stash-migrate`

The api image bundles the built web app. The migrate image contains the SQL
migrations, so the VM never clones this repository.

## App infrastructure

`deploy/infra` creates the Neon project and the R2 bucket. It uses its own HCP
Terraform workspace, `stash-app`, which is separate from the old `stash`
workspace and from the edge workspace.

```sh
task deploy:infra:init
task deploy:infra:plan
task deploy:infra:apply
```

Identifiers live in `deploy/infra/vars/production.tfvars`. Secrets are passed as
`TF_VAR_neon_api_key` and `TF_VAR_cloudflare_api_token`.

After applying, the outputs feed the service environment:

| Output | Environment |
| --- | --- |
| `db_host` | `DB_HOST` |
| `db_name` | `DB_NAME` |
| `db_user` | `DB_USERNAME` |
| `db_password` | `DB_PASSWORD` |
| `r2_endpoint` | `S3_ENDPOINT` |
| `r2_bucket` | `S3_BUCKET` |

The CI `infra` job applies this stack and writes `edge-stash-env` to GCP Secret
Manager from those outputs plus the app secrets below. `edge` reads that secret
at deploy time, so app settings never live in the edge repository.

## CI secrets and variables

| Name | Kind | Used by |
| --- | --- | --- |
| `GCP_SA_KEY` | secret | Terraform auth and Secret Manager |
| `NEON_API_KEY` | secret | `deploy/infra` |
| `CLOUDFLARE_API_TOKEN` | secret | `deploy/infra` (R2) |
| `TF_TOKEN_APP_TERRAFORM_IO` | secret | HCP Terraform |
| `SESSION_SECRET` | secret | service environment |
| `GOOGLE_CLIENT_ID` | secret | service environment |
| `R2_ACCESS_KEY_ID` | secret | service environment |
| `R2_SECRET_ACCESS_KEY` | secret | service environment |
| `EDGE_DISPATCH_TOKEN` | secret | dispatch `service-release` to `edge` |
| `EVENT_BROWSER_USER_IDS` | variable | service environment |

The Google service account needs **Compute Admin** for the edge, **Secret Manager
Admin** to create the service secret, and **Secret Manager Secret Accessor** to
read it.

## Deploy

A push to `main`:

1. runs the tests;
2. applies `deploy/infra`;
3. refreshes `edge-stash-env`;
4. publishes the three images;
5. dispatches `service-release` to `edge` with the commit SHA.

`edge` resolves the SHA, applies the edge infrastructure, fetches `deploy/`, renders
the nginx site, pulls the images, runs migrations, starts api and catchup, and
waits for `/api/version`.

To deploy a commit without pushing, run the `edge` **Deploy** workflow with
`service=stash` and `ref=<sha>`.

To seed the secret by hand:

```sh
cp deploy/env.example /tmp/stash.env
# fill it in
gcloud secrets versions add edge-stash-env --data-file=/tmp/stash.env
```

## Public identity

The public origin is `https://stash.saphix.app`, set by the edge from the
`subdomain` in `service.yaml`. Keep it platform-neutral:

- Google OAuth authorised JavaScript origin: `https://stash.saphix.app`
- `ALLOWED_ORIGINS=https://stash.saphix.app` when CORS is needed
- never bake a `*.trycloudflare.com` hostname into app configuration
