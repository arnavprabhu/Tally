ALTER TABLE "device_codes" ADD COLUMN "request_country" text DEFAULT '' NOT NULL;--> statement-breakpoint
ALTER TABLE "device_codes" ADD COLUMN "request_region" text DEFAULT '' NOT NULL;--> statement-breakpoint
ALTER TABLE "device_codes" ADD COLUMN "request_city" text DEFAULT '' NOT NULL;