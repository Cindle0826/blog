// 讓 .github/workflows/deploy.yml 在不放任何金鑰檔的情況下登入 GCP。
//
// 流程：GitHub 每跑一次 workflow，就簽發一張只活幾分鐘的 OIDC 身分證明（JWT）。
// GCP 的 Workload Identity Pool 認得 GitHub 的簽章，驗證沒問題就換成一張短效的
// 存取權杖，身分是下面的 github-actions-deployer 服務帳號。
// 整條路上沒有任何長效的密碼，所以沒有東西可以外洩。
//
// 比喻：這是「訪客證」，不是「家裡鑰匙」。證只在當天有效、只能進指定的幾扇門。

resource "google_iam_workload_identity_pool" "github_actions" {
  project                   = var.project_id
  workload_identity_pool_id = "github-actions"
  display_name              = "GitHub Actions"

  depends_on = [google_project_service.apis]
}

resource "google_iam_workload_identity_pool_provider" "github_actions" {
  project                            = var.project_id
  workload_identity_pool_id          = google_iam_workload_identity_pool.github_actions.workload_identity_pool_id
  workload_identity_pool_provider_id = "github"
  display_name                       = "GitHub"

  # 把 GitHub 憑證裡的欄位（claim）對應成 GCP 這邊可以拿來比對的屬性。
  attribute_mapping = {
    "google.subject"       = "assertion.sub"
    "attribute.repository" = "assertion.repository"
  }

  # 這一行是整個設定最重要的安全條件：只有 var.github_repository 這一個 repo 簽發的
  # 憑證會被接受。沒有它，任何人的 GitHub repo 只要知道這個 pool 的名字，
  # 都能換到這個服務帳號的權杖。
  attribute_condition = "assertion.repository == \"${var.github_repository}\""

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }
}

resource "google_service_account" "github_actions_deployer" {
  project      = var.project_id
  account_id   = "github-actions-deployer"
  display_name = "Deploys the blog from GitHub Actions"

  depends_on = [google_project_service.apis]
}

// ── 這個服務帳號能做的事，一件一件列，沒有專案層級的權限 ─────────

# 允許上面那個 repo 的 workflow「扮演」這個服務帳號。
resource "google_service_account_iam_member" "github_actions_wif" {
  service_account_id = google_service_account.github_actions_deployer.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github_actions.name}/attribute.repository/${var.github_repository}"
}

# 只能推 image 到這一個倉庫，不是整個專案。
resource "google_artifact_registry_repository_iam_member" "github_actions_ar_writer" {
  project    = var.project_id
  location   = var.region
  repository = google_artifact_registry_repository.images.repository_id
  role       = "roles/artifactregistry.writer"
  member     = "serviceAccount:${google_service_account.github_actions_deployer.email}"
}

# 只能在 blog 這一個 Cloud Run 服務上發佈新版本。
# 刻意不是 roles/run.admin：developer 改不了 IAM 政策，所以誰能呼叫這個服務
# （目前是 allUsers）仍然只有 Terraform 能改。
resource "google_cloud_run_v2_service_iam_member" "github_actions_deploy" {
  project  = var.project_id
  location = var.region
  name     = google_cloud_run_v2_service.server.name
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.github_actions_deployer.email}"
}

# 發佈新版本時，部署者必須被允許「以 blog-server 的身分執行」這個服務，
# 即使這次沒有換執行身分也一樣（Cloud Run 每次發佈都會檢查）。
# 只給這一個服務帳號，不是專案內所有服務帳號。
resource "google_service_account_iam_member" "github_actions_act_as_server" {
  service_account_id = google_service_account.server.name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.github_actions_deployer.email}"
}
