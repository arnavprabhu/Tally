import { desc, eq } from "drizzle-orm";
import { db } from "@/db";
import { alertEvents, alertRules } from "@/db/schema";

export type AlertRule = typeof alertRules.$inferSelect;

export async function listRules(userId: string): Promise<AlertRule[]> {
  return db
    .select()
    .from(alertRules)
    .where(eq(alertRules.userId, userId))
    .orderBy(desc(alertRules.createdAt));
}

export type AlertEventRow = {
  id: string;
  ruleId: string;
  ruleName: string;
  kind: string;
  periodKey: string;
  threshold: number;
  value: number | null;
  message: string;
  firedAt: Date;
};

export async function recentEvents(userId: string, limit = 50): Promise<AlertEventRow[]> {
  const rows = await db
    .select({
      id: alertEvents.id,
      ruleId: alertEvents.ruleId,
      ruleName: alertRules.name,
      kind: alertRules.kind,
      periodKey: alertEvents.periodKey,
      threshold: alertEvents.threshold,
      value: alertEvents.value,
      message: alertEvents.message,
      firedAt: alertEvents.firedAt,
    })
    .from(alertEvents)
    .innerJoin(alertRules, eq(alertRules.id, alertEvents.ruleId))
    .where(eq(alertEvents.userId, userId))
    .orderBy(desc(alertEvents.firedAt))
    .limit(limit);
  return rows;
}
