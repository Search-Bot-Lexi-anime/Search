# Lexi Anime Go API

Gin-based Go service foundation. The existing Python/Aiogram bot, webhook, queue consumers, MongoDB collections and Flask API remain the production compatibility layer until endpoint parity and regression tests are complete.

- GET /health: process liveness.
- GET /ready: intentionally returns 503 until MongoDB readiness and API parity are implemented.

Do not route production traffic here yet. This is deliberate: a green liveness response is not proof that the old API contracts have been migrated.
