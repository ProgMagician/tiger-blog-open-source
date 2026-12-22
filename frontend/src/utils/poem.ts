/**
 * 诗词 / 一言 工具
 *
 * 背景：线上环境访问 https://v1.jinrishici.com/all.json 经常失败（空响应 / 网络错误），
 * 原代码直接 JSON.parse(xhr.responseText) 会抛 "Unexpected end of JSON input"，
 * 导致每个页面控制台报错，且首页诗句空白。
 *
 * 这里提供：
 *  1. safeJsonParse：安全解析，失败返回兜底值，绝不抛异常。
 *  2. 本地兜底诗词 / 语录：外部接口不可达时随机取一条，保证页面永远有内容。
 */

export interface GuShi {
  content: string;
  origin?: string;
  author?: string;
  category?: string;
}

export interface Hitokoto {
  hitokoto: string;
  from?: string;
  from_who?: string;
}

// 本地兜底古诗（均为公有领域名句）
const FALLBACK_POEMS: GuShi[] = [
  { content: "长风破浪会有时，直挂云帆济沧海。", origin: "行路难", author: "李白", category: "古诗词" },
  { content: "山重水复疑无路，柳暗花明又一村。", origin: "游山西村", author: "陆游", category: "古诗词" },
  { content: "人生若只如初见，何事秋风悲画扇。", origin: "木兰花令", author: "纳兰性德", category: "古诗词" },
  { content: "落霞与孤鹜齐飞，秋水共长天一色。", origin: "滕王阁序", author: "王勃", category: "古诗词" },
  { content: "海上生明月，天涯共此时。", origin: "望月怀远", author: "张九龄", category: "古诗词" },
  { content: "采菊东篱下，悠然见南山。", origin: "饮酒", author: "陶渊明", category: "古诗词" },
  { content: "竹杖芒鞋轻胜马，谁怕？一蓑烟雨任平生。", origin: "定风波", author: "苏轼", category: "古诗词" },
  { content: "愿你走出半生，归来仍是少年。", origin: "随笔", author: "佚名", category: "随笔" },
  { content: "星光不问赶路人，时光不负有心人。", origin: "随笔", author: "佚名", category: "随笔" },
  { content: "世间所有相遇，都是久别重逢。", origin: "随笔", author: "佚名", category: "随笔" },
];

// 本地兜底一言
const FALLBACK_QUOTES: Hitokoto[] = [
  { hitokoto: "今天也要元气满满地生活呀。", from: "随笔", from_who: "佚名" },
  { hitokoto: "慢慢来，比较快。", from: "随笔", from_who: "佚名" },
  { hitokoto: "愿你眼中有光，心中有梦。", from: "随笔", from_who: "佚名" },
  { hitokoto: "生活明朗，万物可爱。", from: "随笔", from_who: "佚名" },
  { hitokoto: "所有的美好，都值得被认真对待。", from: "随笔", from_who: "佚名" },
  { hitokoto: "保持热爱，奔赴山海。", from: "随笔", from_who: "佚名" },
  { hitokoto: "愿日子清净，抬头皆是温柔。", from: "随笔", from_who: "佚名" },
  { hitokoto: "做自己的太阳，无需凭借谁的光。", from: "随笔", from_who: "佚名" },
];

const random = <T>(arr: T[]): T => arr[Math.floor(Math.random() * arr.length)];

/** 安全解析 JSON，失败返回兜底值，绝不抛出异常 */
export function safeJsonParse<T>(text: string | undefined | null, fallback: T | null): T | null {
  if (!text || typeof text !== "string" || text.trim() === "") {
    return fallback;
  }
  try {
    return JSON.parse(text) as T;
  } catch {
    return fallback;
  }
}

/** 随机取一条本地兜底古诗 */
export function randomFallbackPoem(): GuShi {
  return { ...random(FALLBACK_POEMS) };
}

/** 随机取一条本地兜底一言 */
export function randomFallbackQuote(): Hitokoto {
  return { ...random(FALLBACK_QUOTES) };
}
