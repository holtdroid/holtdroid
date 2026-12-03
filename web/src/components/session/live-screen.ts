import { agentSocketURL, decodableCodecs, type ScreenStream } from "@holtdroid/device-screen"
import { useQuery } from "@tanstack/react-query"
import { sessionBase } from "@/api/client"

export function displayURL(provider: string, id: string, stream: ScreenStream, base?: string) {
  return agentSocketURL(base ?? sessionBase(provider, id), stream, window.location)
}

export function useDecodableCodecs() {
  return useQuery({ queryKey: ["decodable-codecs"], queryFn: decodableCodecs, staleTime: Infinity }).data
}
