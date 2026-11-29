# Jak tam to słowo?

An iOS app for Russian speakers who learn Polish words, idioms, and grammar. Group members share one deck, practice in both directions, earn XP and daily streaks, and compete in live translation races. The interface is in Polish.

<p align="center">
  <img src="docs/screenshots/study.png" width="280" alt="The Nauka tab with daily goal progress, XP rank, streak flame, combo bonus, queue strip, and a graded idiom card">
</p>

## Highlights

- **Shared group decks:** Add words, idioms, and grammar cards with AI drafts and grammar checks.
- **Motivating study loop:** Track XP, rank levels, daily goals, streaks, combos, and achievement badges.
- **Live group races:** Compete on shared cards with real-time progress bars, podium medals, and push notifications.

## Repository layout

- `app/`: SwiftUI app for iOS 26.
- `backend/`: Go AWS Lambda functions (`api`, `jobs`, `mailevents`, `presignup`) backed by Amazon Aurora DSQL.
- `api/openapi.yaml`: OpenAPI contract that generates the Go server types and the Swift client.
- `infra/`: AWS SAM and CloudFormation templates.
- `site/`: Static website, privacy policy, and Universal Links configuration.
- [GLOSSARY.md](GLOSSARY.md): Project terms.

## Build and test

```bash
# iOS app tests
xcodebuild test -project app/Slowo.xcodeproj -scheme Slowo -destination 'platform=iOS Simulator,name=iPhone 17' -skipPackagePluginValidation

# Backend tests (requires PostgreSQL 16 in TEST_DATABASE_URL)
cd backend && go test ./...
```

## License

[MIT](LICENSE)
