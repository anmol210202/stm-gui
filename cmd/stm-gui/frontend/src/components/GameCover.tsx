import { useState } from "react";
import { steamCapsuleUrl, steamHeaderUrl } from "../api";

interface GameCoverProps {
  appId: number;
  name?: string;
  variant?: "header" | "capsule";
  src?: string;
  className?: string;
}

export function GameCover({
  appId,
  name,
  variant = "header",
  src,
  className = "",
}: GameCoverProps) {
  const [failed, setFailed] = useState(false);
  const url =
    src && src.trim().length > 0
      ? src
      : variant === "capsule"
        ? steamCapsuleUrl(appId)
        : steamHeaderUrl(appId);

  if (failed || !appId) {
    return (
      <div className={`cover-fallback ${variant} ${className}`}>
        <span className="cover-fallback-id">#{appId || "?"}</span>
        {name ? <span className="cover-fallback-name">{name}</span> : null}
      </div>
    );
  }

  return (
    <img
      src={url}
      alt={name ? `${name} cover` : `App ${appId}`}
      className={`cover-img ${variant} ${className}`}
      loading="lazy"
      onError={() => setFailed(true)}
    />
  );
}
