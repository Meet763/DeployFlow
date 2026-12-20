# DeployFlow GitHub App development setup

DeployFlow supports private repositories through a GitHub App. The App is a GitHub integration, not a mobile application. A workspace administrator installs it on a personal account or organization and selects the repositories DeployFlow may access.

## Development configuration

Create a GitHub App at GitHub → Settings → Developer settings → GitHub Apps → New GitHub App. Use these minimum settings for the first private repository flow:

| Setting | Value |
| --- | --- |
| Repository permissions | Metadata read, Contents read, Actions read |
| Webhook events | Installation, Installation repositories |
| Repository access | Only select repositories |
| Webhook active | Enabled |

Contents read lets the backend inspect private repository content. Actions read lets it verify the GitHub Actions run. Add write permissions only when a later feature requires them. Installation tokens are short-lived and scoped to the repositories selected during installation.

After creating the App, generate a private key and download the PEM file. Keep the file outside the repository. Add these values to the backend .env file:

    GITHUB_APP_ID=replace-with-app-id
    GITHUB_APP_SLUG=replace-with-app-slug
    GITHUB_CLIENT_ID=replace-with-client-id
    GITHUB_CLIENT_SECRET=replace-with-client-secret
    GITHUB_PRIVATE_KEY_PATH=C:/secure/deployflow/deployflow.private-key.pem
    GITHUB_WEBHOOK_SECRET=replace-with-random-secret
    GITHUB_API_BASE_URL=https://api.github.com

Enable **Request user authorization (OAuth) during installation**. Set the callback URL to `https://your-domain/api/v1/github/callback` and the webhook URL to `https://your-domain/api/v1/github/webhook`. `GITHUB_APP_ID` is the App ID shown in GitHub App settings. `GITHUB_APP_SLUG` is used to build the installation URL. `GITHUB_PRIVATE_KEY_PATH` points to the downloaded private key on the API server. Set `GITHUB_WEBHOOK_SECRET` to the same value configured in the App webhook settings.

## Installation flow

DeployFlow shows a Connect GitHub action. The user is sent to the GitHub App installation page, chooses a personal account or organization, and selects private repositories. GitHub returns installation information to DeployFlow. The backend stores the installation ID and repository IDs in the platform database.

The backend creates a short-lived installation token only when it needs to read a repository, inspect a workflow, or validate a commit. It never sends the private key or installation token to the browser or Linux agent.

    Connect GitHub
      → GitHub App installation page
      → select account and repositories
      → callback stores installation ID and repository IDs
      → backend requests short-lived token
      → backend reads private repository or build status

For local webhook testing, the API needs a public HTTPS URL. Use a development tunnel and configure:

    https://your-development-host.example/api/v1/github/webhook

The webhook handler verifies X-Hub-Signature-256 against the raw request body and deduplicates the delivery ID before creating build or deployment work.

## Public repository development mode

Public repository setup can work with an `owner/repository` name before a GitHub App is configured. The provider reads public repository metadata and branches without credentials. An App installation is required for the private repository flow.

The application code should depend on a small GitHub provider interface. Local development can use the public or fake provider. Production uses the GitHub App provider. This keeps the deployment workflow unchanged when the App is connected.

## Secrets and GitHub

Never commit .env, the PEM private key, webhook secrets, installation tokens, or personal access tokens. Commit only .env.example. Store production values in the server secret manager or deployment platform secret store. Review and reduce App permissions whenever the product no longer needs a permission.

References: [permission selection](https://docs.github.com/en/apps/creating-github-apps/registering-github-app/choosing-permissions-for-a-github-app), [installation authentication](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/authenticating-as-a-github-app-installation), [App installation](https://docs.github.com/en/apps/using-github-apps/installing-your-own-github-app), and [webhook validation](https://docs.github.com/en/webhooks/using-webhooks/validating-webhook-deliveries).
