// portal/src/pages/api/templates.ts
import type { APIRoute } from 'astro';
import { eq } from 'drizzle-orm';
import { db } from '../../db';
import { templateSnippets } from '../../db/schema';

export const GET: APIRoute = async ({ url }) => {
  const category = url.searchParams.get('category') ?? 'kubernetes';

  const snippets = await db
    .select()
    .from(templateSnippets)
    .where(eq(templateSnippets.category, category));

  return new Response(JSON.stringify(snippets), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
};