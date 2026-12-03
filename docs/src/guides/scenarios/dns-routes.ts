import type { Scenario } from "../types"

export default {
  initial: { page: "session", sessions: 1, tab: "devtools" },
  steps: [
    {
      target: "tab-dns",
      set: { tab: "dns" },
      text: "Open DNS next to DevTools. Every name the device looks up appears here as it happens, with the addresses it got.",
    },
    {
      target: "dns-row-ads",
      action: "look",
      text: "Ordinary answers have no marks; problems stand out. NXDOMAIN means the name doesn't exist: a typo in a config or a domain that was shut down.",
    },
    {
      target: "dns-row-img",
      action: "look",
      text: "far: every address is on another continent than the VPN exit. Here images come from Brazil to a device in the Netherlands, so every request crosses the ocean.",
    },
    {
      target: "dns-row-doh",
      action: "look",
      text: "Block DoH keeps browsers and apps on the device's DNS: their own encrypted DNS would skip the log. Chrome's retries fold into one row with a count.",
    },
    {
      target: "dns-row-api",
      set: { dnsQuery: "api" },
      text: "Click a row for the details: the CNAME chain, every address with its country and network, and the TTL the device got next to the real one.",
    },
    {
      target: "dns-rewrite-btn",
      set: { dnsView: "rewrites", dnsRewrite: true },
      text: "Rewrite this name to point the production app at a staging server: answer api.shop.example.com with 10.0.4.12. No rebuild, no hosts file.",
    },
    {
      target: "dns-rule",
      action: "look",
      text: "A rewrite can also block a name or make it not exist, to test what the app does when an analytics or payment domain is down. TTL 0 makes switching it off instant.",
    },
    {
      target: "tab-routes",
      set: { tab: "routes" },
      text: "Routes shows where the connections actually go: from the device through the VPN location and its exit address to each server.",
    },
    {
      target: "route-row-shop",
      action: "look",
      text: "For Cloudflare, Fastly and Google the tab shows anycast and the site that really answered, here Amsterdam, instead of the country the address is registered in.",
    },
    {
      target: "route-row-api",
      set: { routeName: "api" },
      text: "no reuse: 14 connections to one port in under a minute, each with its own TCP and TLS handshake. Keep-alive or HTTP/2 would carry them over one.",
    },
    {
      target: "routes-flagged",
      set: { routesFlagged: true, routeName: "none" },
      text: "Flagged leaves only what looks off: far servers, connections without reuse, traffic past the VPN and plain HTTP. That list is your network bug report.",
    },
  ],
} satisfies Scenario
