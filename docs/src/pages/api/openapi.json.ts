import { specs } from "../../lib/api-specs"

export function GET() {
  return new Response(JSON.stringify(specs.portal.doc, null, 2), { headers: { "Content-Type": "application/json" } })
}
