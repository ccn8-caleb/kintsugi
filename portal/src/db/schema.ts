// portal/src/db/schema.ts
import { pgTable, uuid, varchar, jsonb, timestamp } from 'drizzle-orm/pg-core';

export interface TemplateSection {
  id: string;
  label: string;
  content: string;
}

export const templateSnippets = pgTable('template_snippets', {
  id: uuid('id').defaultRandom().primaryKey(),
  category: varchar('category', { length: 32 }).notNull(),
  name: varchar('name', { length: 120 }).notNull(),
  sections: jsonb('sections').$type<TemplateSection[]>().notNull().default([]),
  createdAt: timestamp('created_at', { withTimezone: true }).defaultNow().notNull(),
});