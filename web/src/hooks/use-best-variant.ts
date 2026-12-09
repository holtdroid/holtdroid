import type { ArtifactView } from "@/api/client"
import { useArtifacts } from "@/api/queries"
import { bestVariant, variantsOf } from "@/lib/abi"
import { sameApp } from "@/lib/apps"

// build stays undefined until every build is listed, so an ARM variant never
// launches on x86 just because its x86 sibling hasn't loaded yet.
export function useBestVariant(artifact: ArtifactView | null | undefined, abis: string[] | undefined) {
  const artifacts = useArtifacts("")
  const loaded = !!artifacts.data
  const builds = artifacts.data?.items ?? []
  const siblings = artifact ? builds.filter((b) => sameApp(b, artifact)) : []
  const variants = artifact ? variantsOf(builds, artifact) : []
  const build = artifact && loaded ? bestVariant(variants, abis, siblings) : undefined
  return { loaded, build, variants, siblings }
}
