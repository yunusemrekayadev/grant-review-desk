# Grant Review Desk

A Turkish and English workspace for small foundations to record grant applications, assign independent reviewers, and document funding decisions. The demo uses fictional applicants and requests.

![Coordinator dashboard in English](docs/screenshots/coordinator-en.png)

[Completed assessments and funding decision](docs/screenshots/assessment-en.png) · [Reviewer workspace in Turkish on mobile](docs/screenshots/reviewer-tr-mobile.png)

## Features

- **Coordinators** create applications, assign reviewers, upload supporting documents, and record a decision after every assigned review has been submitted.
- **Reviewers** see only assigned applications. They can save a private draft, score impact, feasibility, and budget fit, then submit a review. Other reviewers’ scores and notes stay private.
- **Private attachments** live in an S3-compatible bucket. The Go API checks the viewer’s current access before streaming a download.
- **Audit trail** records application creation, assignments, attachment uploads, final review submissions, and funding decisions. Audit entries and their related writes commit together.

## Stack

| Technology | Reason |
| --- | --- |
| React, TypeScript, Vite | Typed forms and a responsive workspace for coordinators and reviewers. |
| Go 1.27 and pgx | Explicit HTTP permissions, upload limits, and PostgreSQL transactions. |
| PostgreSQL 17 | Stores applications, accounts, sessions, reviews, and the audit trail. An application-row lock serializes competing workflow changes. |
| AWS SDK for Go v2 and RustFS | S3-compatible private storage using a standard client. |
| Go test, Node Test Runner, Playwright, axe-core | Exercise validation, application state, HTTP access control, real S3 downloads, and browser journeys. |
| Docker Compose and GitHub Actions | Reproduce local and CI environments and package the verified runtime. |

## Architecture

```mermaid
flowchart LR
    User["Coordinator or reviewer"] --> UI["React interface /tr and /en"]
    UI --> API["Go HTTP API"]
    API --> Session["Hashed session lookup and role checks"]
    Session --> Transaction["Application-scoped transaction"]
    Transaction --> DB[("PostgreSQL")]
    API --> Gate["Authorized document streaming"]
    Gate --> Storage[("Private S3 bucket")]
```

```text
cmd/desk/               Server and provisioning commands
internal/desk/          HTTP handlers, sessions, schema, transaction and S3 adapters
src/                    React workspace, typed forms and translations
tests/                  TypeScript unit, HTTP/S3 integration, and Chromium tests
.github/workflows/      CI and branch environment verification
```

### Database schema

```mermaid
erDiagram
    USERS ||--o{ SESSIONS : authenticates
    USERS ||--o{ REVIEWS : writes
    USERS ||--o{ AUDIT_EVENTS : acts
    APPLICATIONS ||--o{ REVIEWS : assigned_to
    APPLICATIONS ||--o{ ATTACHMENTS : contains
    APPLICATIONS ||--o{ AUDIT_EVENTS : records
    USERS {
        uuid id PK
        text email UK
        text role
        bytea password_hash
    }
    SESSIONS {
        bytea token_hash PK
        uuid user_id FK
        timestamptz expires_at
    }
    APPLICATIONS {
        uuid id PK
        bigint reference UK
        text title
        bigint amount
        text decision
        timestamptz decided_at
    }
    REVIEWS {
        uuid application_id PK
        uuid reviewer_id PK
        smallint impact
        smallint feasibility
        smallint budget
        text notes
        timestamptz submitted_at
    }
    ATTACHMENTS {
        uuid id PK
        uuid application_id FK
        text object_key UK
        text content_type
    }
    AUDIT_EVENTS {
        bigint id PK
        uuid application_id FK
        uuid actor_id FK
        text action
        timestamptz created_at
    }
```

Assignments, submissions, uploads, and decisions acquire the application lock before changing shared state. The coordinator’s read projection omits draft scores and notes. A file’s stored metadata and audit entry commit together after an upload. The server checks whether metadata survived a failed commit before attempting object cleanup.

## Run the demo

Use Docker Compose and Bash, Git Bash, or WSL from the repository root.

```bash
printf 'POSTGRES_PASSWORD=%s\nAWS_ACCESS_KEY_ID=%s\nAWS_SECRET_ACCESS_KEY=%s\nDESK_DEMO_PASSWORD=%s\nDESK_DEMO_MODE=true\n' \
  "$(openssl rand -hex 24)" "$(openssl rand -hex 12)" "$(openssl rand -hex 24)" "$(openssl rand -hex 24)" > .env
docker compose up --build -d --wait
docker compose run --rm bootstrap seed
```

Open [English](http://127.0.0.1:4192/en) or [Türkçe](http://127.0.0.1:4192/tr), then choose a demo role. Compose binds the app to loopback and keeps PostgreSQL and S3 on its private network. The volumes preserve application records and uploaded files.

For an authenticated workspace, set `DESK_DEMO_MODE=false`, set `DESK_ORIGIN` to the public HTTPS origin, and set `DESK_SECURE_COOKIES=true`. Provision an account using the `create-user` command. Run it again with role `reviewer` for each reviewer account.

```bash
export DESK_USER_EMAIL='coordinator@example.org'
export DESK_USER_NAME='Grant Coordinator'
export DESK_USER_ROLE=coordinator
read -rsp 'Account password (12–72 bytes): ' DESK_USER_PASSWORD
export DESK_USER_PASSWORD
docker compose run --rm -e DESK_USER_EMAIL -e DESK_USER_NAME -e DESK_USER_ROLE -e DESK_USER_PASSWORD bootstrap create-user
unset DESK_USER_PASSWORD
```

The server can use managed PostgreSQL through `DATABASE_URL` and an existing private bucket through `DESK_S3_BUCKET`. Set `DESK_S3_ENDPOINT` only for a custom S3 provider. The runtime uses standard AWS credential resolution. Back up both data stores together.

## Test the project

Use Go 1.27.5 and Node.js 24 or newer. Run integration and browser tests against a disposable seeded Compose workspace.

```bash
go test ./...
go vet ./...
npm ci
npm run check
npm test
npx playwright install chromium
export DESK_TEST_PASSWORD="$(sed -n 's/^DESK_DEMO_PASSWORD=//p' .env)"
npm run test:api
npm run test:e2e
npm run screenshots
```

The integration suite verifies signed-in and anonymous access, draft isolation, real object-storage downloads, audit entries, and the outcome of concurrent funding decisions.

## GitHub environments

GitHub Actions verifies `main`, `dev`, and `test` independently. Each successful run records the tested commit in its matching GitHub Environment and attaches the Docker image. Public hosting requires a running Go server, PostgreSQL, and S3-compatible storage.

## Design asset

The dashboard photograph was generated with OpenAI’s built-in image generation tool and saved to [`public/images/review-folders.webp`](public/images/review-folders.webp). DM Sans and Instrument Serif are self-hosted under the [SIL Open Font Licenses](public/fonts).

<details>
<summary>Image generation prompt</summary>

> Photorealistic editorial still life for a sophisticated foundation grant review dashboard, landscape 3:2. On a dark deep forest-green felt tabletop, a small neat stack of pale sage and warm ivory paper folders, a brass clip and an unmarked pencil lie at a diagonal on the right two-thirds. One corner of a simple round clear glass paperweight catches directional late afternoon light. Refined materials, matte olive cardboard, generous negative space, subtle botanical shadows from an off-camera window, architectural photography, earthy amber light against moss green. All paper is plain and blank, no letters, no words, no logos, no numbers, no watermarks, no people.

</details>

## Roadmap

- Add funding rounds and configurable assessment rubrics.
- Add conflict-of-interest declarations and decision exports.

## License

[MIT](LICENSE)
