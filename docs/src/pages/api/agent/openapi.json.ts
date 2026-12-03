import { specs } from "../../../lib/api-specs"

export function GET() {
  return new Response(JSON.stringify(specs.agent.doc, null, 2), { headers: { "Content-Type": "application/json" } })
}
