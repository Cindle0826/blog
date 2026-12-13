variable "project_id" {
  description = "GCP project ID"
  type        = string
  default     = "cindle-blog"
}

variable "region" {
  description = "GCP region for all resources. Also the Firestore location, which is permanent once the database exists."
  type        = string
  default     = "asia-east1"
}

variable "billing_account" {
  description = "Billing account ID for the budget alert. Format: XXXXXX-XXXXXX-XXXXXX. Find with: gcloud billing accounts list"
  type        = string
}

variable "budget_amount" {
  description = "Monthly budget alert threshold, in the billing account's own currency (TWD for this account). The blog is designed to stay inside the free tier, so any non-zero spend is a signal that something is wrong — hence a deliberately tiny number."
  type        = number
  default     = 1
}

variable "server_image" {
  description = "Container image for cmd/server. Defaults to a public placeholder so the first apply can stand the service up before any real image exists."
  type        = string
  default     = "us-docker.pkg.dev/cloudrun/container/hello"
}

variable "max_instances" {
  description = "Hard cap on Cloud Run instances. This caps the RATE the service can run at (and so how fast a bill can grow), not the monthly total: a flood that lasts a month is still a month of bills, which is what the budget alert and scripts/05-kill-switch.sh are for. One instance is enough here because Firebase Hosting's CDN answers repeat requests; raise it only if the logs show requests being rejected for lack of capacity."
  type        = number
  default     = 1
}

variable "site_base_url" {
  description = "Public origin of the site, no trailing slash. Feeds view.Site.BaseURL, which every canonical URL, og:image and sitemap entry is built from. Points at the Cloud Run URL until the custom domain is live."
  type        = string
  default     = ""
}

variable "purge_origins" {
  description = "Origins whose CDN cache the Go server clears after the admin saves, publishes or deletes a post (POST /api/cache/purge). Firebase Hosting keys its cache by host, so the same page on cindle.dev and cindle-blog.web.app is two cached copies and each host needs its own PURGE. Each entry is scheme://host with no path and no trailing slash. Empty means the server sends nothing (local development). Both the custom domain and the default web.app host serve the site, so both are listed."
  type        = list(string)
  default     = ["https://cindle.dev", "https://cindle-blog.web.app"]

  validation {
    condition     = alltrue([for o in var.purge_origins : can(regex("^https?://[^/?#@]+$", o))])
    error_message = "Each purge_origins entry must look like https://host - no path, no trailing slash, no credentials."
  }
}

variable "admin_uids" {
  description = "Firebase Auth UIDs allowed to use the admin API. Get yours from the Firebase console under Authentication → Users after signing in once. Not a secret — a UID identifies an account but grants nothing on its own; the server still verifies a signed ID token before comparing against this list. Empty means the admin API is closed to everyone, which is the correct default: a typo here should lock you out, never let the world in."
  type        = list(string)
  default     = []
}

variable "github_repository" {
  description = "GitHub repo (owner/name) whose workflows may deploy. Enforced by the Workload Identity provider's attribute_condition: a token from any other repo is rejected before it can reach the service account."
  type        = string
  default     = "Cindle0826/blog"
}

variable "trusted_proxies" {
  description = "Number of reverse proxies in front of the Go server, counted from the right of X-Forwarded-For. Cloud Run reached directly (the *.run.app URL) is 1. Put Firebase Hosting in front and it becomes 2 (Hosting, then Cloud Run) - verify against the log rather than trusting this comment, see PLAN 6.5. Too small logs Google's addresses (obvious); too large lets visitors forge the logged IP (silent), so when unsure pick the smaller number."
  type        = number
  default     = 2

  validation {
    condition     = var.trusted_proxies >= 0 && var.trusted_proxies == floor(var.trusted_proxies)
    error_message = "trusted_proxies must be a whole number >= 0."
  }
}
