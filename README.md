# Jak tam to słowo?

An iOS app for Russian speakers who learn Polish words, idioms, and grammar. Group members share one collection of cards, study in both directions, earn XP and daily streaks, and compete in live translation races. The interface is in Polish.

<p align="center">
  <img src="docs/screenshots/study.png" width="280" alt="The Nauka tab with daily goal progress, XP rank, streak flame, combo bonus, queue strip, and a graded idiom card">
</p>

## Highlights

- **Shared group collections:** Add words, idioms, and grammar cards with AI drafts and grammar checks.
- **Study progress:** Track XP, rank levels, daily goals, streaks, combos, and achievement badges.
- **Live group races:** Compete on shared cards with real-time progress bars, podium medals, and push notifications.

## Repository layout

- `app/`: SwiftUI app for iOS 26.
- `backend/`: Go Cloud Run API service (`api`), migration runner (`migrate`), and user admin CLI (`admin`) backed by Cloud SQL PostgreSQL 18 and Vertex AI.
- `api/openapi.yaml`: OpenAPI contract that generates the Go server types and the Swift client.
- `infra/terraform/`: Google Cloud Terraform configuration for Cloud Run, Cloud SQL, Artifact Registry, Secret Manager, and IAM.
- [GLOSSARY.md](GLOSSARY.md): Project terms.

## Build and test

```bash
# iOS app tests
xcodebuild test -project app/Slowo.xcodeproj -scheme Slowo -destination 'platform=iOS Simulator,name=iPhone 17' -skipPackagePluginValidation

# Backend tests (requires PostgreSQL 18 with C.UTF-8 builtin locale in TEST_DATABASE_URL)
cd backend && go test -race ./...
```

## License

[MIT](LICENSE)
