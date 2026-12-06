# State lives in HCP Terraform. Create the `stash-app` workspace before the first
# `terraform init`, or comment out the cloud block to keep state on disk.
terraform {
  cloud {
    organization = "davidnguyen"

    workspaces {
      name = "stash-app"
    }
  }
}
