import createClient from "openapi-fetch"
import type { components as AgentComponents, paths as AgentPaths } from "./agent"
import type { components, paths } from "./schema"

type Schemas = components["schemas"]
type AgentSchemas = AgentComponents["schemas"]

export type Identity = Schemas["Identity"]
export type ArtifactView = Schemas["ArtifactView"]
export type ArtifactList = Schemas["ArtifactList"]
export type ArtifactsEvent = Schemas["ArtifactsEvent"]
export type UploadsInfo = Schemas["UploadsInfo"]
export type Visibility = NonNullable<ArtifactView["meta"]["visibility"]>
export type ProviderView = Schemas["ProviderView"]
export type SessionView = Schemas["SessionView"]
export type SessionShare = Schemas["SessionShare"]
export type WatchSessionView = Schemas["WatchSessionView"]
export type SessionsEvent = Schemas["SessionsEvent"]
export type SessionState = SessionView["state"]
export type Location = Schemas["Location"]
export type SSHInfo = Schemas["SSHInfo"]
export type Computer = Schemas["Computer"]
export type ComputerList = Schemas["ComputerList"]
export type AppDataView = Schemas["AppDataView"]
export type AppDataList = Schemas["AppDataList"]
export type AppDataChoice = Schemas["AppDataChoice"]
export type WebViewView = Schemas["WebViewView"]
export type MapView = Schemas["MapView"]
export type RecordingView = Schemas["RecordingView"]
export type RecordingList = Schemas["RecordingList"]
export type RecordingDetail = Schemas["RecordingDetail"]
export type RecordingManifest = Schemas["RecordingManifest"]
export type RecordingSegment = Schemas["RecordingSegment"]
export type RecordingChunk = Schemas["RecordingChunk"]
export type RecordingAudio = Schemas["RecordingAudio"]
export type RecordingMarker = Schemas["RecordingMarker"]
export type MarkerIcon = RecordingMarker["icon"]
export type RecordingMode = Schemas["RecordingList"]["mode"]
export type RecordingEvent = Schemas["RecordingEvent"]
export type DevToolsEntry = Schemas["DevToolsEntry"]
export type DevToolsRequest = Schemas["DevToolsRequest"]
export type DevToolsConsole = Schemas["DevToolsConsole"]
export type DevToolsValue = Schemas["DevToolsValue"]
export type DevToolsSocket = Schemas["DevToolsSocket"]
export type DevToolsFrame = Schemas["DevToolsFrame"]
export type DevToolsPage = Schemas["DevToolsPage"]
export type DevToolsTiming = Schemas["DevToolsTiming"]
export type RecordingInfo = Schemas["RecordingInfoData"]
export type ReferenceView = Schemas["ReferenceView"]
export type ReferenceList = Schemas["ReferenceList"]
export type PixelFrame = Schemas["PixelFrame"]
export type PixelMark = Schemas["PixelMark"]
export type PixelInsets = Schemas["PixelInsets"]
export type MediaView = Schemas["MediaView"]
export type MediaList = Schemas["MediaList"]
export type ErrorDetail = Schemas["ErrorDetail"]
export type Slot = Schemas["Slot"]
export type Display = Schemas["Display"]
export type CutoutShape = Schemas["CutoutShape"]
export type Maintenance = Schemas["Maintenance"]
export type ProviderInventory = Schemas["ProviderInventory"]
export type DevToolsFrontendView = Schemas["DevToolsFrontendView"]
export type InventoryDevice = Schemas["InventoryDevice"]
export type DeviceInfo = Schemas["DeviceInfo"]
export type HostInfo = Schemas["HostInfo"]

export type DevToolsTarget = AgentSchemas["DevToolsTarget"]
export type UIHierarchy = AgentSchemas["UIHierarchy"]
export type UINode = AgentSchemas["UINode"]
export type SystemBars = AgentSchemas["SystemBars"]
export type StatusEvent = AgentSchemas["StatusEvent"]
export type Network = AgentSchemas["Network"]
export type Clipboard = AgentSchemas["Clipboard"]
export type Vibration = AgentSchemas["Vibration"]
export type Screen = AgentSchemas["Screen"]
export type DeviceState = AgentSchemas["DeviceState"]
export type Tunnels = AgentSchemas["Tunnels"]
export type ReverseTunnel = AgentSchemas["ReverseTunnel"]
export type Metrics = AgentSchemas["Metrics"]
export type Temperature = AgentSchemas["Temperature"]
export type DeviceSettings = AgentSchemas["DeviceSettings"]
export type DNSState = AgentSchemas["DNSState"]
export type Microphone = AgentSchemas["Microphone"]
export type MicrophoneSource = Microphone["source"]
export type Camera = AgentSchemas["Camera"]
export type CameraSource = Camera["source"]
export type DNSSettings = AgentSchemas["DNSSettings"]
export type DNSRewrite = AgentSchemas["DNSRewrite"]
export type DNSQuery = AgentSchemas["DNSQuery"]
export type DNSEvent = AgentSchemas["DNSEvent"]
export type DNSPreset = Schemas["DNSPreset"]
export type NetworkProfile = NonNullable<DeviceState["networkProfile"]>
export type NetworkProfileInfo = AgentSchemas["NetworkProfileInfo"]
export type NetworkLink = AgentSchemas["NetworkLink"]
export type NetworkPath = AgentSchemas["NetworkPath"]
export type NetworkRegionInfo = AgentSchemas["NetworkRegionInfo"]
export type NetworkRegionSettings = AgentSchemas["NetworkRegionSettings"]
export type NetworkRoute = AgentSchemas["NetworkRoute"]
export type NetworkServerInfo = AgentSchemas["NetworkServerInfo"]
export type DeviceAction = AgentPaths["/v1/device/actions/{action}"]["post"]["parameters"]["path"]["action"]
export type DeviceInput = AgentSchemas["DeviceInput"]

export const api = createClient<paths>({ baseUrl: "" })

export function sessionBase(provider: string, id: string) {
  return `/s/${encodeURIComponent(provider)}/${encodeURIComponent(id)}`
}

export function watchBase(token: string) {
  return `/api/v1/watch/${encodeURIComponent(token)}/agent`
}

export function agentClient(provider: string, id: string, base?: string) {
  return createClient<AgentPaths>({ baseUrl: base ?? sessionBase(provider, id) })
}

export class ApiError extends Error {
  constructor(
    readonly status: number,
    message: string,
    readonly details: ErrorDetail[] = [],
  ) {
    super(message)
  }
}

type Result<T> = { data?: T; error?: unknown; response: Response }

export async function unwrap<T>(request: Promise<Result<T>>): Promise<T> {
  const { data, error, response } = await request
  if (error !== undefined || !response.ok) {
    const detail =
      error && typeof error === "object" && "detail" in error && typeof error.detail === "string"
        ? error.detail
        : response.statusText
    const details =
      error && typeof error === "object" && "errors" in error && Array.isArray(error.errors)
        ? (error.errors as ErrorDetail[])
        : []
    throw new ApiError(response.status, detail || `Request failed (${response.status})`, details)
  }
  return data as T
}
export type Connection = AgentSchemas["Connection"]
export type IPInfo = Schemas["IPInfo"]
