import { type ReactNode, useEffect, useRef, useState } from "react";
import { channelLogoAttempts } from "../../lib/player-logo";
import type { Channel } from "../../types/player";

interface ChannelLogoProps {
  channel: Pick<Channel, "name" | "logo" | "logoFallback">;
  /** 两个地址都不可用时，列表显示首字徽章，浮层收起图片。 */
  placeholder?: ReactNode;
  /** 台标底盘容器类（列表里是深色底）；省略则只渲染 <img>（浮层用）。 */
  className?: string;
  /** <img> 自身类。 */
  imgClassName?: string;
  /** 列表内开启浏览器原生懒加载：上千行只在可视区附近真正取图。 */
  lazy?: boolean;
}

/** 切台或更新台标地址时重置失败状态，避免沿用上一张图的加载进度。 */
export function ChannelLogo(props: ChannelLogoProps) {
  const urls = channelLogoAttempts(props.channel);
  return <LogoImage key={JSON.stringify(urls)} urls={urls} {...props} />;
}

function LogoImage({ channel, urls, placeholder, className, imgClassName, lazy }: ChannelLogoProps & { urls: string[] }) {
  const [attempt, setAttempt] = useState(0);
  const timerRef = useRef(0);
  useEffect(() => () => window.clearTimeout(timerRef.current), []);
  const src = urls[attempt];
  const handleError = () => {
    if (src === urls[attempt + 1]) {
      window.clearTimeout(timerRef.current);
      timerRef.current = window.setTimeout(() => setAttempt(attempt + 1), 1500);
    } else {
      setAttempt(attempt + 1);
    }
  };
  const image = src ? (
    <img
      key={attempt}
      src={src}
      alt={channel.name}
      referrerPolicy="no-referrer"
      loading={lazy ? "lazy" : undefined}
      decoding="async"
      className={imgClassName}
      onError={handleError}
    />
  ) : placeholder ?? null;

  if (!className) return image;
  return <div className={className}>{image}</div>;
}
