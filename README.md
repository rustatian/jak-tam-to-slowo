# Jak tam to słowo?

An iOS app for Russian speakers who learn Polish words, idioms, and grammar. Group members share one collection of cards, study in both directions, earn XP and daily streaks, and compete in live translation races. The interface is in Polish.

<p align="center">
  <img src="docs/screenshots/study.png" width="280" alt="The Nauka tab with daily goal progress, XP rank, streak flame, combo bonus, queue strip, and a graded idiom card">
</p>

## Highlights

- **Shared group collections:** Add words, idioms, and grammar cards with one-step multi-meaning AI drafts (`gemini-helium` on Vertex AI `global`) and grammar checks.
- **Study progress:** Track XP, rank levels, daily goals, streaks, combos, and achievement badges.
- **Live group races:** Compete on shared cards with real-time progress bars, podium medals, and push notifications.

## Repository layout

- `app/`: SwiftUI app for iOS 26 with cached profile startup and split request timeouts.
- `backend/`: Go Cloud Run API service (`api`), migration runner (`migrate`), and user admin CLI (`admin`) backed by Cloud SQL PostgreSQL 18 and Vertex AI (`gemini-helium`, `global`). The API initializes the database pool, Vertex AI, and APNs in parallel before binding `:8080`, while `/ready` reports database readiness. The `review_grade_cache` table caches Vertex AI review grades in PostgreSQL and clears them on card edits, card archiving, or account deletion.
- `api/openapi.yaml`: OpenAPI contract that generates the Go server types and the Swift client.
- `infra/terraform/`: Google Cloud Terraform configuration for Cloud Run, Cloud SQL, Artifact Registry, Secret Manager, monitoring alerts, and IAM.
- `.github/workflows/testflight-renewal.yml`: Scheduled workflow that archives and uploads a fresh TestFlight build every two months so builds do not expire after 90 days.
- [GLOSSARY.md](GLOSSARY.md): Project terms.

## Build and test

```bash
# iOS app tests
xcodebuild test -project app/Slowo.xcodeproj -scheme Slowo -destination 'platform=iOS Simulator,name=iPhone 18 Pro' -skipPackagePluginValidation

# Backend tests (requires PostgreSQL 18 with C.UTF-8 builtin locale in TEST_DATABASE_URL)
cd backend && go test -race ./...
```

## License

[MIT](LICENSE)
