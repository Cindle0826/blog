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

// ── 這個服務帳號能做的事，一件一件列。除了最後一組 Hosting 的角色，
//    都只綁在單一資源上，不是整個專案 ─────────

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

// ── 部署 Firebase Hosting（firebase deploy --only hosting）─────────
//
// Hosting 沒有「只綁在某個站台上」的 IAM，這四個角色只能給在專案層級。
// 清單來自官方 action-hosting-deploy 的 service-account 文件，外加 firebase-tools
// 的一個已知需求（serviceUsageConsumer）。範圍已經盡量小：
//
//   firebasehosting.admin   上傳檔案、建立版本、發佈到正式站
//   run.viewer              rewrite 到 Cloud Run 時，部署前要確認那個服務存在（只讀）
//   serviceusage.apiKeysViewer  firebase CLI 部署時會讀專案的 API 金鑰設定（只讀）
//   serviceusage.serviceUsageConsumer  讓 CLI 能以這個專案的名義呼叫 Google API
//
// 沒給 firebaseauth.admin：那是「預覽頻道」要把預覽網址加進授權網域才用的，我們不用。
// 這幾個都不能改 Cloud Run、不能讀寫 Firestore、不能動 IAM。
//
// 這份清單沒有實際跑過：第一次執行 Hosting 部署如果回 permission denied，
// 錯誤訊息會指出缺哪個權限，再補一行即可。
locals {
  github_actions_hosting_roles = [
    "roles/firebasehosting.admin",
    "roles/run.viewer",
    "roles/serviceusage.apiKeysViewer",
    "roles/serviceusage.serviceUsageConsumer",
  ]
}

resource "google_project_iam_member" "github_actions_hosting" {
  for_each = toset(local.github_actions_hosting_roles)

  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.github_actions_deployer.email}"
}
