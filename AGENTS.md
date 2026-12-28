# jak-tam-to-slowo Rules

- After every merged PR on `main`, push an SSH-signed annotated SemVer tag (`git tag -s vX.Y.Z -m "vX.Y.Z: <short STE summary>"` and `git push origin vX.Y.Z`).
- Use minor bumps for `feat` and patch bumps for `fix`.
