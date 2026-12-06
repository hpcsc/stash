variable "project_name" {
  description = "Prefix for resource names."
  type        = string
  default     = "stash"
}

# --- Neon ---

variable "neon_org_id" {
  description = "Neon organisation ID (Account Settings → Organization settings)."
  type        = string
}

variable "neon_api_key" {
  description = "Neon API key (set from NEON_API_KEY in CI)."
  type        = string
  sensitive   = true
  default     = ""
}

variable "neon_region_id" {
  description = "Neon region (e.g. aws-us-east-1, aws-ap-southeast-2)."
  type        = string
  default     = "aws-us-east-1"
}

# --- Cloudflare R2 ---

variable "cloudflare_account_id" {
  description = "Cloudflare account ID."
  type        = string
}

variable "cloudflare_api_token" {
  description = "Cloudflare API token (set from CLOUDFLARE_API_TOKEN in CI)."
  type        = string
  sensitive   = true
  default     = ""
}

variable "r2_bucket_name" {
  description = "R2 bucket name for file storage."
  type        = string
  default     = "stash-files"
}
