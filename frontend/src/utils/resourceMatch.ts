import type {appType} from "@/types/app"

const wxHistoryFields = [
  "wx_capture_type",
  "wx_role",
  "wx_match_status",
]

export const normalizeResourceDescription = (desc?: string): string => {
  return (desc || "").replace(/\s+/g, " ").trim()
}

export const isWechatVideoResource = (row: appType.MediaInfo): boolean => {
  if (row.Classify !== "video") {
    return false
  }

  const other = row.OtherData || {}
  return wxHistoryFields.some(field => Object.prototype.hasOwnProperty.call(other, field))
}

export const isCurrentWechatPlaybackResource = (row: appType.MediaInfo): boolean => {
  return row.Classify === "video" && row.OtherData?.wx_role === "playback"
}

export const resourceStableHistoryKey = (row: appType.MediaInfo): string => {
  const description = normalizeResourceDescription(row.Description)
  const size = Math.trunc(Number(row.Size))
  if (!description || !Number.isFinite(size) || size <= 0) {
    return ""
  }

  return `${description}|${size}`
}

export const findExistingResourceIndex = (resources: appType.MediaInfo[], row: appType.MediaInfo): number => {
  const index = resources.findIndex(item => item.Id === row.Id || item.UrlSign === row.UrlSign)
  if (index !== -1) {
    return index
  }

  if (!isWechatVideoResource(row)) {
    return -1
  }

  const stableKey = resourceStableHistoryKey(row)
  if (!stableKey) {
    return -1
  }

  return resources.findIndex(item => isWechatVideoResource(item) && resourceStableHistoryKey(item) === stableKey)
}

export const restoreCachedResources = (resources: appType.MediaInfo[]): appType.MediaInfo[] => {
  return resources.map(row => {
    const restored = {
      ...row,
      Status: row.Status === "running" || row.Status === "pending" ? "ready" : row.Status,
      SavePath: row.Status === "running" || row.Status === "pending" ? "" : row.SavePath,
    }

    if (!isWechatVideoResource(row) || row.OtherData?.wx_role !== "playback") {
      return restored
    }

    return {
      ...restored,
      OtherData: {
        ...row.OtherData,
        wx_role: "candidate",
        wx_match_status: "cached_playback_history",
      },
    }
  })
}
