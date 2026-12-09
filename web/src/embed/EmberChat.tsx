import React from "react";

export interface EmberChatProps {
  host: string;
  token?: string;
  theme?: "auto" | "dark" | "light";
  height?: string | number;
  width?: string | number;
}

/**
 * React component wrapper for embedding Ember in any React application.
 */
export function EmberChat({
  host,
  token = "",
  theme = "auto",
  height = 560,
  width = "100%",
}: EmberChatProps) {
  const base = host.replace(/\/+$/, "");
  const src = `${base}/embed?token=${encodeURIComponent(token)}&theme=${encodeURIComponent(theme)}`;
  return (
    <iframe
      src={src}
      title="Ember Data Assistant"
      style={{
        width,
        height,
        border: "1px solid #2A2A33",
        borderRadius: 12,
        background: "#0B0B0F",
      }}
    />
  );
}
