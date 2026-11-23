import { defineConfig } from "drizzle-kit";

// D1 (SQLite) migrations, applied with `cf d1 migrations apply` (see MIGRATION_PLAN.md).
// The original Postgres migrations are kept in drizzle-pg/ for reference and the data export.
export default defineConfig({
  schema: "./src/db/schema.ts",
  out: "./migrations",
  dialect: "sqlite",
});
