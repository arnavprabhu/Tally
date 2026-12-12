ALTER TABLE "usage_hourly" ADD COLUMN "free_tokens" bigint DEFAULT 0 NOT NULL;--> statement-breakpoint
ALTER TABLE "usage_hourly" ADD COLUMN "free_cost_usd" numeric(14, 6) DEFAULT 0 NOT NULL;