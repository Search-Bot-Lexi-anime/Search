# Lexi Anime TypeScript support service

Fastify + TypeScript + Zod foundation for supporting backend workflows and shared validation. It is intentionally not connected to Telegram queues or production APIs yet. The event endpoint validates a strict payload but does not enqueue or mutate data. Keep it out of production routing until authentication, durable delivery, idempotency and contract tests are implemented.
