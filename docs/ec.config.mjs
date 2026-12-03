// @ts-check
import { pluginCollapsibleSections } from "@expressive-code/plugin-collapsible-sections"
import { defineEcConfig } from "@astrojs/starlight/expressive-code"

export default defineEcConfig({
  themes: ["github-dark-default", "github-light-default"],
  plugins: [pluginCollapsibleSections()],
  defaultProps: { collapseStyle: "collapsible-auto" },
  styleOverrides: {
    borderRadius: "12px",
    borderColor: "var(--hd-bd)",
    codeBackground: "var(--hd-sf2)",
    codeFontFamily: "var(--hd-mono)",
    codeFontSize: "13px",
    uiFontFamily: "var(--hd-font)",
    frames: {
      shadowColor: "transparent",
      frameBoxShadowCssValue: "none",
      editorTabBarBackground: "var(--hd-sf2)",
      editorActiveTabBackground: "var(--hd-sf2)",
      editorActiveTabForeground: "var(--hd-mu)",
      editorActiveTabIndicatorTopColor: "transparent",
      editorActiveTabIndicatorBottomColor: "var(--hd-tx)",
      editorTabBarBorderBottomColor: "var(--hd-bd)",
      terminalTitlebarBackground: "var(--hd-sf2)",
      terminalTitlebarForeground: "var(--hd-mu)",
      terminalTitlebarBorderBottomColor: "var(--hd-bd)",
      terminalTitlebarDotsForeground: "var(--hd-bd)",
      terminalBackground: "var(--hd-sf2)",
      inlineButtonForeground: "var(--hd-mu)",
      inlineButtonBorder: "var(--hd-bd)",
      tooltipSuccessBackground: "var(--hd-inv)",
      tooltipSuccessForeground: "var(--hd-invtx)",
    },
  },
})
