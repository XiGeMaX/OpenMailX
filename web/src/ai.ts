import { api } from "./api";
import { state } from "./workspace";
import type {
  AIAssistantActionInput,
  AIAssistantActionResult,
  AIReasoningEffort,
} from "./types";

export interface AIProviderPreset {
  id: string;
  label: string;
  baseUrl: string;
  model: string;
  local?: boolean;
}

export const aiProviderPresets: AIProviderPreset[] = [
  {
    id: "openai",
    label: "OpenAI",
    baseUrl: "https://api.openai.com/v1",
    model: "gpt-5-mini",
  },
  {
    id: "deepseek",
    label: "DeepSeek",
    baseUrl: "https://api.deepseek.com/v1",
    model: "deepseek-chat",
  },
  {
    id: "openrouter",
    label: "OpenRouter",
    baseUrl: "https://openrouter.ai/api/v1",
    model: "openai/gpt-4.1-mini",
  },
  {
    id: "qwen",
    label: "通义千问 / DashScope",
    baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    model: "qwen-plus",
  },
  {
    id: "kimi",
    label: "Kimi / Moonshot",
    baseUrl: "https://api.moonshot.cn/v1",
    model: "kimi-k2.5",
  },
  {
    id: "siliconflow",
    label: "SiliconFlow",
    baseUrl: "https://api.siliconflow.cn/v1",
    model: "deepseek-ai/DeepSeek-V3.2",
  },
  {
    id: "ollama",
    label: "Ollama",
    baseUrl: "http://localhost:11434/v1",
    model: "qwen3:8b",
    local: true,
  },
  {
    id: "custom",
    label: "Custom OpenAI-compatible",
    baseUrl: "",
    model: "",
  },
];

export const aiReasoningOptions: Array<{ id: AIReasoningEffort; key: string }> = [
  { id: "off", key: "settings.ai.reasoning.off" },
  { id: "low", key: "settings.ai.reasoning.low" },
  { id: "medium", key: "settings.ai.reasoning.medium" },
  { id: "high", key: "settings.ai.reasoning.high" },
];

export function aiAssistantReady(): boolean {
  const config = state.aiAssistantConfig;
  return Boolean(config.enabled && config.baseUrl.trim() && config.model.trim());
}

export function runAIAssistantAction(input: AIAssistantActionInput): Promise<AIAssistantActionResult> {
  return api.post<AIAssistantActionResult>("/api/v1/ai-assistant/actions", input);
}
