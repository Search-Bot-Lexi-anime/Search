import Fastify from "fastify";
import cors from "@fastify/cors";
import { z } from "zod";

const app = Fastify({ logger: true, bodyLimit: 1_048_576, trustProxy: true });
const port = Number(process.env.PORT || 8081);
const host = process.env.HOST || "0.0.0.0";

await app.register(cors, { origin: process.env.CORS_ORIGIN?.split(",").map((value) => value.trim()) ?? false, credentials: false });
app.get("/health", async () => ({ ok: true, service: "lexi-anime-support", status: "healthy" }));
app.get("/ready", async (_request, reply) => reply.code(503).send({ ok: false, status: "not_configured", message: "Supporting service routes are not connected to production dependencies yet." }));

const supportRequest = z.object({ requestId: z.string().min(1).max(100), event: z.string().min(1).max(80) }).strict();
app.post("/internal/events/validate", async (request, reply) => {
  const parsed = supportRequest.safeParse(request.body);
  if (!parsed.success) return reply.code(400).send({ ok: false, error: "Invalid event payload", issues: parsed.error.issues });
  return reply.code(202).send({ ok: true, accepted: false, message: "Validation-only endpoint; event delivery is not enabled." });
});

try { await app.listen({ port, host }); }
catch (error) { app.log.error(error); process.exit(1); }
