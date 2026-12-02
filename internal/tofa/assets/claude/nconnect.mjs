var __esm = (fn, res, err) => () => {
  if (fn)
    try {
      res = fn(fn = 0);
    } catch (e) {
      err = [e];
    }
  if (err)
    throw err[0];
  return res;
};

// packages/models/dist/index.js
function modelsDevReleaseTime(model) {
  const raw = model?.release_date;
  const parsed = raw ? Date.parse(raw) : Number.NaN;
  return Number.isFinite(parsed) ? parsed : 0;
}
function minimumReasoningEffort(modelId) {
  return MIN_REASONING_EFFORT[modelId];
}
function maximumReasoningEffort(modelId) {
  return MAX_REASONING_EFFORT[modelId];
}
function requiresReasoningOnAssistantTurns(modelId) {
  return REQUIRES_REASONING_ON_ASSISTANT_TURNS.has(modelId);
}
function requiresSingleSystemMessage(modelId) {
  return SINGLE_SYSTEM_MESSAGE_MODEL_IDS.has(modelId);
}
function acceptsReasoningEffort(modelId) {
  return REASONING_EFFORT_MODEL_IDS.has(modelId);
}
function noReasoningTemplateArgs(modelId, effort) {
  return effort === "none" && TEMPLATE_THINKING_SWITCH_MODEL_IDS.has(modelId) ? { thinking: false } : {};
}
function priceToMillion(value) {
  const perToken = typeof value === "string" ? Number.parseFloat(value) : value ?? 0;
  if (!Number.isFinite(perToken) || perToken <= 0) {
    return 0;
  }
  return perToken * TOKENS_PER_MILLION;
}
function isPublishedPrice(value) {
  if (value === null || value === undefined || value === "") {
    return false;
  }
  const parsed = typeof value === "string" ? Number.parseFloat(value) : value;
  return Number.isFinite(parsed) && parsed >= 0;
}
function parseModalities(modality) {
  const known = ["text", "audio", "image", "video", "pdf"];
  const isKnown = (v) => known.includes(v);
  const [inputRaw = "text", outputRaw = "text"] = (modality ?? "text->text").split("->");
  const parse = (side) => {
    const parts = side.split("+").map((p) => p.trim().toLowerCase()).filter(isKnown);
    return parts.length > 0 ? parts : ["text"];
  };
  return { input: parse(inputRaw), output: parse(outputRaw) };
}
function rawOutputIsText(modality) {
  const output = (modality ?? "text->text").split("->")[1] ?? "text";
  return output.split("+").map((part) => part.trim().toLowerCase()).includes("text");
}
function capability(override, api, feature, fromModelsDev) {
  if (override !== undefined)
    return override;
  if (Array.isArray(api.supported_features))
    return api.supported_features.includes(feature);
  return fromModelsDev ?? true;
}
function mapApiModel(api, override, modelsDev) {
  const modalities = parseModalities(api.architecture?.modality);
  const attachment = modalities.input.includes("image");
  const apiContext = typeof api.context_length === "number" && api.context_length > 0 ? api.context_length : 0;
  const context = Math.max(apiContext, override?.minContext ?? 0) || DEFAULT_CONTEXT;
  const output = override?.outputLimit ?? Math.min(context, modelsDev?.limit?.output ?? DEFAULT_OUTPUT_LIMIT, DEFAULT_OUTPUT_LIMIT);
  return {
    id: api.id,
    name: override?.name ?? api.name ?? api.id,
    anthropicAlias: override?.anthropicAlias ?? null,
    cost: {
      input: priceToMillion(api.pricing?.prompt),
      output: priceToMillion(api.pricing?.completion),
      cache_read: priceToMillion(api.pricing?.input_cache_read),
      cache_read_published: isPublishedPrice(api.pricing?.input_cache_read)
    },
    limit: { context, output },
    attachment,
    reasoning: capability(override?.reasoning, api, "reasoning", modelsDev?.reasoning),
    temperature: override?.temperature ?? true,
    tool_call: capability(override?.tool_call, api, "tools", modelsDev?.tool_call),
    modalities
  };
}
function buildCatalog(apiModels, modelsDev = {}) {
  const seenIds = new Set(apiModels.filter((m) => m && typeof m.id === "string" && m.id.length > 0).map((m) => m.id));
  const bundledFallbackRows = CATALOG_SNAPSHOT.filter((m) => BUNDLED_FALLBACK_MODEL_IDS.has(m.id) && !seenIds.has(m.id));
  const sourceModels = [...apiModels, ...bundledFallbackRows];
  const defs = sourceModels.filter((m) => m && typeof m.id === "string" && m.id.length > 0).filter((m) => rawOutputIsText(m.architecture?.modality)).map((m) => mapApiModel(m, CURATED_OVERRIDES[m.id], modelsDev[m.id]));
  const releasedAt = (d) => modelsDevReleaseTime(modelsDev[d.id]);
  const orderOf = (d) => CURATED_OVERRIDES[d.id]?.order ?? ORDER_FALLBACK;
  const selectable = defs.filter((d) => d.tool_call).sort((a, b) => orderOf(a) - orderOf(b) || releasedAt(b) - releasedAt(a) || a.name.localeCompare(b.name));
  const visionRankOf = (d) => CURATED_OVERRIDES[d.id]?.visionRank ?? ORDER_FALLBACK;
  const vision = defs.filter((d) => d.attachment).sort((a, b) => visionRankOf(a) - visionRankOf(b) || a.name.localeCompare(b.name));
  const byId = new Map(defs.map((d) => [d.id, d]));
  const defaultModel = byId.get(DEFAULT_MODEL_ID) ?? selectable[0] ?? defs[0];
  if (!defaultModel) {
    throw new Error("Nebius catalog is empty: no chat models available.");
  }
  return { all: defs, selectable, vision, byId, defaultModel, sourceIds: seenIds };
}
function fromSnapshot(id) {
  const model = SNAPSHOT_CATALOG.byId.get(id);
  if (!model) {
    throw new Error(`Snapshot is missing required model "${id}".`);
  }
  return model;
}
function getSelectableModels() {
  return activeCatalog.selectable;
}
function getVisionModels() {
  return activeCatalog.vision;
}
function getDefaultModel() {
  return activeCatalog.defaultModel;
}
function findModelById(id) {
  return activeCatalog.byId.get(id);
}
function isVisionModel(model) {
  return model.attachment && model.modalities.input.includes("image");
}
function resolveModelByKeys(list, value, keys, defaultId) {
  const defaultModel = list.find((model) => model.id === defaultId) ?? list[0];
  if (!value) {
    return defaultModel;
  }
  return list.find((model) => keys.some((key) => key(model) === value));
}
var CATALOG_SNAPSHOT, NEBIUS_BASE_URL = "https://api.tokenfactory.nebius.com/v1", TOKENS_PER_MILLION = 1e6, CURATED_OVERRIDES, BUNDLED_FALLBACK_MODEL_IDS, DEFAULT_MODEL_ID = "zai-org/GLM-5.3-Flash", REASONING_EFFORT_MODEL_IDS, MIN_REASONING_EFFORT, MAX_REASONING_EFFORT, TEMPLATE_THINKING_SWITCH_MODEL_IDS, REQUIRES_REASONING_ON_ASSISTANT_TURNS, SINGLE_SYSTEM_MESSAGE_MODEL_IDS, ORDER_FALLBACK = 1000, DEFAULT_OUTPUT_LIMIT = 32768, DEFAULT_CONTEXT = 131072, SNAPSHOT_CATALOG, GLM_5_2, GLM_5_3, DEEPSEEK_V4_PRO_0813, MUSE_SPARK_OPEN, KIMI_K3_1_PRO, INKLING_2_SMALL, GPT_OSS_120B, NEMOTRON_3_NANO, MINIMAX_M3, REFLECTION_BEAM, DEEPSEEK_V4_1_FLASH_1017, MINIMAX_M3_1_FLASH, QWEN_3_8_27B, NEMOTRON_3_5_SUPER_VL, SELECTABLE_MODELS, VISION_MODELS, VISION_PRIMARY, activeCatalog, VISION_PROMPT;
var init_dist = __esm(() => {
  CATALOG_SNAPSHOT = [
    {
      id: "deepseek-ai/DeepSeek-V4.1-Flash-1017",
      name: "DeepSeek V4.1 Flash 1017",
      description: "DeepSeek’s multimodal Flash model for reasoning, coding and tool-driven workflows, with text and image input and text output.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.0000003",
        input_cache_read: "0.000000006",
        completion: "0.0000012",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "MiniMaxAI/MiniMax-M3.1-Flash",
      name: "MiniMax-M3.1-Flash",
      description: "MiniMax-M3.1-Flash is a native multimodal mixture-of-experts model for coding, agentic workflows, computer use, and cybersecurity. It supports text, image, and video inputs with a context window of up to 1M tokens.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.00000015",
        input_cache_read: "0.000000015",
        completion: "0.0000006",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "reflection/beam",
      name: "Reflection Beam 1.0",
      description: "Beam is Reflection’s open-weight, instruction-tuned text model for coding, reasoning and agentic tool use. Its mixture-of-experts architecture has 501.3B total parameters and 23.4B active parameters. It supports a 1M-token context window, was developed predominantly for English, and has a knowledge cutoff of June 30, 2026.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.00000025",
        input_cache_read: "0.00000005",
        completion: "0.000001",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "nvidia/Nemotron-3.5-Super-VL",
      name: "Nemotron 3.5 Super VL",
      description: "NVIDIA's multimodal model for visual understanding, coding, reasoning, and tool use. It processes text, images, and video to generate text responses.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.0000003",
        input_cache_read: "0.00000006",
        completion: "0.0000009",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "nvidia/Nemotron-3_5-Lightning",
      name: "Nemotron-3.5-Lightning",
      description: "NVIDIA's 30B-parameter hybrid MoE model with 3B active parameters per token, designed for efficient agentic reasoning, tool use, coding, and long-context workflows.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.00000006",
        input_cache_read: "0.00000003",
        completion: "0.00000024",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "Qwen/Qwen3.8-27B",
      name: "Qwen3.8-27B",
      description: "Qwen3.8-27B is Qwen's dense 27B-parameter reasoning model for coding, professional work, research, and long-horizon agentic tasks. This NVFP4 serverless deployment supports tool calling and a native 262K context window.",
      context_length: 262144,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.00000045",
        input_cache_read: "0.0000001",
        completion: "0.000003",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "meta-models/muse-spark-open",
      name: "Muse Spark Open",
      description: "Meta’s 816B-parameter mixture-of-experts model for coding and agentic workflows, with about 42B active parameters, image and video input, reasoning and tool use.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.00000125",
        input_cache_read: "0.00000015",
        completion: "0.00000425",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "zai-org/GLM-5.3",
      name: "GLM-5.3",
      description: "Z.ai's GLM-5.3 in NVFP4 with DFlash2 speculative decoding: a 750B-parameter mixture-of-experts model for coding, agentic workflows, reasoning, tool use, and long-context tasks over a 1M-token window.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000014",
        input_cache_read: "0.00000026",
        completion: "0.0000044",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "deepseek-ai/DeepSeek-V4-Pro-0813",
      name: "DeepSeek-V4-Pro-0813",
      description: "DeepSeek V4 Pro 0813 is DeepSeek's official V4 Pro release for advanced reasoning, coding, tool use, and long-horizon agentic workflows.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.00000132",
        input_cache_read: "0.00000004",
        completion: "0.00000396",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "MiniMaxAI/MiniMax-M3",
      name: "MiniMax-M3",
      description: "MiniMax-M3 is a 428B MoE reasoning model with 1M context, served on B200 via vLLM with EAGLE3 speculative decoding.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000003",
        input_cache_read: "0.00000006",
        completion: "0.0000012",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "zai-org/GLM-5.2",
      name: "GLM-5.2",
      description: "Zhipu AI's latest flagship multimodal model with strong bilingual (Chinese-English) reasoning, long-context understanding, advanced tool use, and agent-oriented capabilities.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000014",
        input_cache_read: "0.00000014",
        completion: "0.0000044",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "moonshotai/Kimi-K3.1-Pro",
      name: "Kimi-K3.1-Pro",
      description: "Moonshot AI’s open-weight multimodal mixture-of-experts model for reasoning, coding and agentic tool use. It accepts text and images and generates text, with a 1M-token context window, 2.8T total parameters and 104B active parameters.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.000002",
        input_cache_read: "0.0000002",
        completion: "0.00001",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "moonshotai/Kimi-K3",
      name: "Kimi-K3",
      description: "Moonshot AI's Kimi K3 frontier open-weights MoE model (NVFP4, 1M context) with DSpark speculative decoding, strong agentic tool use, reasoning, and coding.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.000003",
        input_cache_read: "0.0000003",
        completion: "0.000015",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "zai-org/GLM-5.3-Flash",
      name: "GLM-5.3-Flash",
      description: "Z.ai's 320B-parameter, 18B-active mixture-of-experts model for coding, agentic workflows, reasoning, tool use, and long-context tasks.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.00000015",
        input_cache_read: "0.00000003",
        completion: "0.0000005",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "thinkingmachines/Inkling-2-Small",
      name: "Inkling-2-Small",
      description: "Thinking Machines Lab's multimodal model. It accepts text and images and generates text, with a 1M-token context window and 594B total parameters.",
      context_length: 1048576,
      architecture: { modality: "text+image->text" },
      pricing: {
        prompt: "0.0000003",
        input_cache_read: "0.00000006",
        completion: "0.000001",
        image: "0"
      },
      supported_features: ["tools", "json_mode", "structured_outputs", "reasoning"]
    },
    {
      id: "nvidia/Nemotron-3-Ultra-550b-a55b",
      name: "Nemotron-3-Ultra-550b-a55b",
      description: "Nemotron 3 Ultra is a 550B hybrid MoE model from NVIDIA, optimized for the most demanding multi-agent AI and complex reasoning tasks.",
      context_length: 1048576,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.000001",
        input_cache_read: "0.00000012",
        completion: "0.000003",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "nvidia/nemotron-3-super-120b-a12b",
      name: "Nemotron-3-Super-120b-a12b",
      description: "Nemotron 3 Super is a 120B hybrid MoE model optimized for efficient multi-agent AI and complex reasoning tasks.",
      context_length: 262144,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000003",
        input_cache_read: "0.00000006",
        completion: "0.0000009",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B",
      name: "Nemotron-3-Nano-30B-A3B",
      description: "Compact MoE model optimized for efficient reasoning, chat, and coding with strong multilingual support and long-context RAG/agent workflows.",
      context_length: 262144,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.00000006",
        input_cache_read: "0.000000012",
        completion: "0.00000024",
        image: "0"
      },
      supported_features: ["tools", "reasoning"]
    },
    {
      id: "openai/gpt-oss-120b",
      name: "gpt-oss-120b",
      description: "Open-weight agentic model with configurable reasoning, full CoT visibility, strong tool use, and fine-tuning support.",
      context_length: 131072,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.00000015",
        input_cache_read: "0.0000001",
        completion: "0.0000006",
        image: "0"
      },
      supported_features: ["tools", "json_mode", "structured_outputs", "reasoning"]
    },
    {
      id: "NousResearch/Hermes-4-405B",
      name: "Hermes-4-405B",
      description: "Hybrid-reasoning model trained on verified CoT traces for strong math, coding, and step-by-step reliability.",
      context_length: 131072,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.000001",
        input_cache_read: "0.0000002",
        completion: "0.000003",
        image: "0"
      },
      supported_features: ["tools", "json_mode", "structured_outputs", "reasoning"]
    },
    {
      id: "Qwen/Qwen3-235B-A22B-Instruct-2507",
      name: "Qwen3-235B-A22B-Instruct-2507",
      description: "Balanced Qwen3 flagship tuned for strong general reasoning, chat quality, and tool use.",
      context_length: 262144,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000002",
        input_cache_read: "0.00000005",
        completion: "0.0000006",
        image: "0"
      },
      supported_features: ["tools", "json_mode", "structured_outputs"]
    },
    {
      id: "Qwen/Qwen3-30B-A3B-Instruct-2507",
      name: "Qwen3-30B-A3B-Instruct-2507",
      description: "Versatile 30B instruct model optimized for high-quality chat, reasoning, and coding.",
      context_length: 262144,
      architecture: { modality: "text->text" },
      pricing: {
        prompt: "0.0000001",
        input_cache_read: "0.0000001",
        completion: "0.0000003",
        image: "0"
      },
      supported_features: ["tools", "json_mode", "structured_outputs"]
    }
  ];
  CURATED_OVERRIDES = {
    "zai-org/GLM-5.3": {
      name: "GLM 5.3",
      anthropicAlias: "nebius-glm-5-3",
      order: 2
    },
    "deepseek-ai/DeepSeek-V4-Pro-0813": {
      name: "DeepSeek V4 Pro 0813",
      anthropicAlias: "nebius-deepseek-v4-pro-0813",
      order: 3
    },
    "meta-models/muse-spark-open": {
      name: "Muse Spark Open",
      anthropicAlias: "nebius-muse-spark-open",
      minContext: 1048576,
      order: 4
    },
    "zai-org/GLM-5.2": {
      name: "GLM 5.2",
      anthropicAlias: "nebius-glm-5-2",
      outputLimit: 164000,
      minContext: 262144,
      order: 5
    },
    "deepseek-ai/DeepSeek-V4.1-Flash-1017": {
      name: "DeepSeek V4.1 Flash 1017",
      anthropicAlias: "nebius-deepseek-v4-1-flash-1017",
      order: 7
    },
    "reflection/beam": {
      name: "Reflection Beam",
      anthropicAlias: "nebius-reflection-beam",
      outputLimit: 131072,
      order: 8
    },
    "MiniMaxAI/MiniMax-M3.1-Flash": {
      name: "MiniMax M3.1 Flash",
      anthropicAlias: "nebius-minimax-m3-1-flash",
      order: 9
    },
    "zai-org/GLM-5.3-Flash": {
      name: "GLM 5.3 Flash · default",
      anthropicAlias: "nebius-glm-5-3-flash",
      outputLimit: 131072,
      minContext: 1024000,
      order: 0
    },
    "moonshotai/Kimi-K3.1-Pro": {
      name: "Kimi K3.1 Pro",
      anthropicAlias: "nebius-kimi-k3-1-pro",
      outputLimit: 131072,
      minContext: 1048576,
      order: 1
    },
    "thinkingmachines/Inkling-2-Small": {
      name: "Inkling 2 Small",
      anthropicAlias: "nebius-inkling-2-small",
      outputLimit: 131072,
      minContext: 1048576,
      order: 2
    },
    "nvidia/Nemotron-3-Ultra-550b-a55b": {
      name: "Nemotron 3 Ultra",
      anthropicAlias: "nebius-nemotron-3-ultra",
      outputLimit: 131072,
      order: 15
    },
    "nvidia/nemotron-3-super-120b-a12b": {
      name: "Nemotron 3 Super",
      anthropicAlias: "nebius-nemotron-3-super",
      order: 17
    },
    "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B": {
      name: "Nemotron 3 Nano",
      anthropicAlias: "nebius-nemotron-3-nano",
      order: 19
    },
    "openai/gpt-oss-120b": {
      name: "gpt-oss 120B",
      anthropicAlias: "nebius-gpt-oss-120b",
      order: 22
    },
    "NousResearch/Hermes-4-405B": {
      name: "Hermes 4 405B",
      anthropicAlias: "nebius-hermes-4-405b",
      order: 24
    },
    "Qwen/Qwen3-235B-A22B-Instruct-2507": {
      name: "Qwen3 235B Instruct",
      anthropicAlias: "nebius-qwen3-235b-instruct",
      order: 26
    },
    "Qwen/Qwen3-30B-A3B-Instruct-2507": {
      name: "Qwen3 30B Instruct",
      anthropicAlias: "nebius-qwen3-30b-instruct",
      order: 28
    },
    "moonshotai/Kimi-K3": {
      name: "Kimi K3",
      anthropicAlias: "nebius-kimi-k3",
      outputLimit: 131072,
      minContext: 1048576,
      order: 1
    },
    "Qwen/Qwen3.8-27B": {
      name: "Qwen 3.8 27B",
      anthropicAlias: "nebius-qwen-3-8-27b",
      order: 12
    },
    "nvidia/Nemotron-3.5-Super-VL": {
      name: "Nemotron 3.5 Super VL",
      anthropicAlias: "nebius-nemotron-3-5-super-vl",
      order: 14,
      visionRank: 0
    },
    "nvidia/Nemotron-3_5-Lightning": {
      name: "Nemotron 3.5 Lightning",
      anthropicAlias: "nebius-nemotron-3-5-lightning",
      order: 16
    },
    "MiniMaxAI/MiniMax-M3": {
      name: "MiniMax M3",
      outputLimit: 128000,
      minContext: 196608,
      order: 30
    }
  };
  BUNDLED_FALLBACK_MODEL_IDS = new Set([
    "zai-org/GLM-5.3",
    "meta-models/muse-spark-open",
    "deepseek-ai/DeepSeek-V4-Pro-0813",
    "moonshotai/Kimi-K3.1-Pro",
    "thinkingmachines/Inkling-2-Small"
  ]);
  REASONING_EFFORT_MODEL_IDS = new Set([
    "zai-org/GLM-5.3-Flash",
    "zai-org/GLM-5.3",
    "zai-org/GLM-5.2",
    "meta-models/muse-spark-open",
    "moonshotai/Kimi-K3",
    "moonshotai/Kimi-K3.1-Pro",
    "reflection/beam",
    "deepseek-ai/DeepSeek-V4.1-Flash-1017",
    "MiniMaxAI/MiniMax-M3.1-Flash",
    "Qwen/Qwen3.8-27B",
    "nvidia/Nemotron-3.5-Super-VL",
    "nvidia/Nemotron-3_5-Lightning",
    "thinkingmachines/Inkling-2-Small",
    "nvidia/Nemotron-3-Ultra-550b-a55b",
    "nvidia/nemotron-3-super-120b-a12b",
    "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B",
    "openai/gpt-oss-120b"
  ]);
  MIN_REASONING_EFFORT = {
    "zai-org/GLM-5.3-Flash": "low",
    "zai-org/GLM-5.3": "low",
    "meta-models/muse-spark-open": "low",
    "reflection/beam": "low",
    "nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B": "low",
    "openai/gpt-oss-120b": "low"
  };
  MAX_REASONING_EFFORT = {
    "meta-models/muse-spark-open": "xhigh",
    "Qwen/Qwen3.8-27B": "xhigh",
    "openai/gpt-oss-120b": "high"
  };
  TEMPLATE_THINKING_SWITCH_MODEL_IDS = new Set([
    "thinkingmachines/Inkling-2-Small"
  ]);
  REQUIRES_REASONING_ON_ASSISTANT_TURNS = new Set(["reflection/beam"]);
  SINGLE_SYSTEM_MESSAGE_MODEL_IDS = new Set([
    "Qwen/Qwen3.8-27B",
    "google/gemma-3-27b-it"
  ]);
  SNAPSHOT_CATALOG = buildCatalog(CATALOG_SNAPSHOT);
  GLM_5_2 = fromSnapshot("zai-org/GLM-5.2");
  GLM_5_3 = fromSnapshot("zai-org/GLM-5.3");
  DEEPSEEK_V4_PRO_0813 = fromSnapshot("deepseek-ai/DeepSeek-V4-Pro-0813");
  MUSE_SPARK_OPEN = fromSnapshot("meta-models/muse-spark-open");
  KIMI_K3_1_PRO = fromSnapshot("moonshotai/Kimi-K3.1-Pro");
  INKLING_2_SMALL = fromSnapshot("thinkingmachines/Inkling-2-Small");
  GPT_OSS_120B = fromSnapshot("openai/gpt-oss-120b");
  NEMOTRON_3_NANO = fromSnapshot("nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B");
  MINIMAX_M3 = fromSnapshot("MiniMaxAI/MiniMax-M3");
  REFLECTION_BEAM = fromSnapshot("reflection/beam");
  DEEPSEEK_V4_1_FLASH_1017 = fromSnapshot("deepseek-ai/DeepSeek-V4.1-Flash-1017");
  MINIMAX_M3_1_FLASH = fromSnapshot("MiniMaxAI/MiniMax-M3.1-Flash");
  QWEN_3_8_27B = fromSnapshot("Qwen/Qwen3.8-27B");
  NEMOTRON_3_5_SUPER_VL = fromSnapshot("nvidia/Nemotron-3.5-Super-VL");
  SELECTABLE_MODELS = SNAPSHOT_CATALOG.selectable;
  VISION_MODELS = SNAPSHOT_CATALOG.vision;
  VISION_PRIMARY = SNAPSHOT_CATALOG.vision[0] ?? GLM_5_2;
  activeCatalog = SNAPSHOT_CATALOG;
  VISION_PROMPT = "Describe this image for a coding assistant that cannot see it. " + "Be concise but specific: layout, UI elements, colors, any text (quote it " + "verbatim), diagrams, charts, or notable details. If it is a screenshot, " + "describe the visible UI. Keep it under 150 words.";
});

// packages/cli/src/lib/nebius-core.ts
import { mkdir, readFile, writeFile, rename } from "node:fs/promises";
import path from "node:path";
async function readJsonIfExists(filePath) {
  try {
    const raw = await readFile(filePath, "utf8");
    return raw.trim() ? JSON.parse(raw) : {};
  } catch (err) {
    if (isNodeError(err) && err.code === "ENOENT") {
      return {};
    }
    const message = err instanceof Error ? err.message : String(err);
    throw new Error(`Failed to read ${filePath}: ${message}`);
  }
}
async function writeJsonAtomic(filePath, value) {
  await mkdir(path.dirname(filePath), { recursive: true });
  const serialized = `${JSON.stringify(value, null, 2)}
`;
  const tmpPath = `${filePath}.tmp-${process.pid}`;
  await writeFile(tmpPath, serialized, { mode: 384 });
  await rename(tmpPath, filePath);
}
function isNodeError(err) {
  return err instanceof Error && "code" in err;
}
var NEBIUS_BASE_URL2;
var init_nebius_core = __esm(() => {
  init_dist();
  NEBIUS_BASE_URL2 = NEBIUS_BASE_URL;
});

// packages/cli/src/lib/global-config.ts
import os from "node:os";
import path2 from "node:path";
function nconnectHome(home = os.homedir()) {
  return path2.join(home, ".nconnect");
}
var init_global_config = __esm(() => {
  init_nebius_core();
});

// packages/cli/src/lib/auto-decider.ts
import { createHash } from "node:crypto";

// packages/cli/src/lib/debug-log.ts
import { appendFile } from "node:fs/promises";
var warnedAboutDebugLogWrite = false;
function writeDebugLogLine(line) {
  process.stderr.write(line);
  const logPath = process.env.NCONNECT_DEBUG_LOG;
  if (!logPath) {
    return;
  }
  appendFile(logPath, line).catch((err) => {
    if (warnedAboutDebugLogWrite) {
      return;
    }
    warnedAboutDebugLogWrite = true;
    process.stderr.write(`[nconnect debug] failed to append debug log: ${err instanceof Error ? err.message : String(err)}
`);
  });
}

// packages/cli/src/lib/proxy-debug.ts
function writeProxyDebugLog(prefix, options, label, value) {
  if (!options?.debug) {
    return;
  }
  const payload = typeof value === "function" ? value() : value;
  writeDebugLogLine(`[${prefix}] ${label}: ${JSON.stringify(payload)}
`);
}

// packages/cli/src/lib/auto-decider.ts
var DEFAULT_NEBIUS_DECIDER_MODEL = "google/gemma-3-27b-it";
var DEFAULT_JEV_URL = "https://api.typesafe.ai/v1/systemone";
var DEFAULT_LAYA_URL = "http://127.0.0.1:8000/v1/systemone";
var DEFAULT_LAYA_MODEL = "typed-decisions";
var DEFAULT_DECIDER_TIMEOUT_MS = 2500;
var DECIDER_HARD_TIMEOUT_MS = 20000;
var MAX_PROMPT_CHARS = 6000;
var CACHE_ENTRIES = 500;
var INSTRUCTIONS = "You route coding requests to a model tier. Judge only how hard the request is to get right.";
var ROUTINE = "Small or well specified work. A rename, a flag, a typo or crash with an obvious local cause, running a command; or new code whose behaviour a spec, examples or tests spell out, in files the request names.";
var MODERATE = "The goal is clear but the approach is not: real design choices are left open, or changes must stay consistent across several files.";
var HARD = "The cause or the approach is unknown: diagnosing a symptom, investigating, cross-cutting design, or subtle concurrency, state or correctness reasoning.";
function clip(prompt) {
  if (prompt.length <= MAX_PROMPT_CHARS) {
    return prompt;
  }
  const head = Math.floor(MAX_PROMPT_CHARS * 0.7);
  return `${prompt.slice(0, head)}
[...]
${prompt.slice(-(MAX_PROMPT_CHARS - head))}`;
}
async function postJson(fetchImpl, url, apiKey, body, timeoutMs) {
  const controller = new AbortController;
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetchImpl(url, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...apiKey ? { Authorization: `Bearer ${apiKey}` } : {}
      },
      body: JSON.stringify(body),
      signal: controller.signal
    });
    if (!response.ok) {
      throw new Error(`HTTP ${response.status}`);
    }
    return await response.json();
  } finally {
    clearTimeout(timer);
  }
}
async function askNebius(config, prompt, context, fetchImpl, timeoutMs) {
  const json = await postJson(fetchImpl, `${context.nebiusBaseUrl.replace(/\/+$/, "")}/chat/completions`, context.nebiusApiKey, {
    model: config.model ?? DEFAULT_NEBIUS_DECIDER_MODEL,
    messages: [
      {
        role: "system",
        content: `${INSTRUCTIONS}
A = routine: ${ROUTINE}
B = moderate: ${MODERATE}
C = hard: ${HARD}
Answer with one letter: A, B or C.`
      },
      { role: "user", content: `Request: ${prompt}` }
    ],
    max_tokens: 1,
    temperature: 0,
    logprobs: true,
    top_logprobs: 8
  }, timeoutMs);
  const tops = json.choices?.[0]?.logprobs?.content?.[0]?.top_logprobs ?? [];
  const mass = { A: 0, B: 0, C: 0 };
  for (const top of tops) {
    const token = top.token.trim();
    if (token === "A" || token === "B" || token === "C") {
      mass[token] += Math.exp(top.logprob);
    }
  }
  return difficultyFrom(mass.A, mass.B, mass.C);
}
function difficultyFrom(routine, moderate, hard) {
  const total = routine + moderate + hard;
  if (!(total > 0)) {
    return;
  }
  return Math.min(1, Math.max(0, (0.5 * moderate + hard) / total));
}
async function askSystemOne(config, prompt, fetchImpl, timeoutMs) {
  const laya = config.kind === "laya";
  const json = await postJson(fetchImpl, config.url ?? (laya ? DEFAULT_LAYA_URL : DEFAULT_JEV_URL), config.apiKey, {
    model: config.model ?? (laya ? DEFAULT_LAYA_MODEL : "jev-latest"),
    state: laya ? { body: `Request: ${prompt}` } : `Request: ${prompt}`,
    questions: {
      tier: {
        type: "choice",
        instructions: INSTRUCTIONS,
        criteria: laya ? { routine: ROUTINE, hard: HARD } : { routine: ROUTINE, moderate: MODERATE, hard: HARD }
      }
    }
  }, timeoutMs);
  const tier = json.answers?.tier;
  const p = tier?.probabilities;
  const num = (value) => typeof value === "number" && Number.isFinite(value) ? value : 0;
  const fromProbabilities = p ? difficultyFrom(num(p.routine), num(p.moderate), num(p.hard)) : undefined;
  if (fromProbabilities !== undefined) {
    return fromProbabilities;
  }
  return tier?.choice === "hard" ? 1 : tier?.choice === "moderate" ? 0.5 : tier?.choice === "routine" ? 0 : undefined;
}
function isDroppedConnection(err) {
  if (!(err instanceof Error) || err.name === "AbortError") {
    return false;
  }
  return !/^HTTP \d+$/.test(err.message);
}
var NO_ANSWER_TTL_MS = 5 * 60000;
var cache = new Map;
var inFlight = new Map;
function cacheKey(config, prompt) {
  return createHash("sha256").update(`${config.kind}
${config.model ?? ""}
${config.url ?? ""}
${prompt}`).digest("hex");
}
function decidedDifficulty(config, prompt) {
  if (!config || !prompt) {
    return;
  }
  return cache.get(cacheKey(config, prompt))?.difficulty;
}
async function primeAutoDecider(config, prompt, context) {
  if (!config || !prompt) {
    return;
  }
  const key = cacheKey(config, prompt);
  const known = cache.get(key);
  if (known && (known.difficulty !== undefined || now() - known.at < NO_ANSWER_TTL_MS)) {
    return;
  }
  const waitMs = config.timeoutMs ?? DEFAULT_DECIDER_TIMEOUT_MS;
  const waitFor = (work) => Promise.race([work, new Promise((resolve) => setTimeout(resolve, waitMs).unref?.())]);
  const running = inFlight.get(key);
  if (running) {
    return waitFor(running);
  }
  const run = (async () => {
    const started = Date.now();
    const fetchImpl = context.fetchImpl ?? fetch;
    const timeoutMs = Math.max(waitMs, context.hardTimeoutMs ?? DECIDER_HARD_TIMEOUT_MS);
    let difficulty;
    let error;
    const clipped = clip(prompt);
    const ask = () => config.kind === "nebius" ? askNebius(config, clipped, context, fetchImpl, timeoutMs) : askSystemOne(config, clipped, fetchImpl, timeoutMs);
    try {
      try {
        difficulty = await ask();
      } catch (err) {
        if (!isDroppedConnection(err) || Date.now() - started > 500) {
          throw err;
        }
        difficulty = await ask();
      }
    } catch (err) {
      error = err instanceof Error ? err.name === "AbortError" ? "timeout" : err.message : "error";
    }
    cache.delete(key);
    cache.set(key, { difficulty, at: now() });
    if (cache.size > CACHE_ENTRIES) {
      const oldest = cache.keys().next();
      if (!oldest.done) {
        cache.delete(oldest.value);
      }
    }
    writeProxyDebugLog("nconnect proxy", context, "auto decider", {
      decider: config.kind,
      ...difficulty === undefined ? { answer: "none" } : { difficulty: Number(difficulty.toFixed(3)) },
      ...error ? { error } : {},
      ms: Date.now() - started,
      ...Date.now() - started > waitMs ? { late: true } : {}
    });
  })().finally(() => inFlight.delete(key));
  inFlight.set(key, run);
  return waitFor(run);
}
var now = () => Date.now();

// packages/cli/src/lib/auto-model.ts
init_dist();
var AUTO_MODEL_ID = "nconnect/auto";
var AUTO_MODEL_ALIAS = "nebius-auto";
var AUTO_FAST_MODEL_ENV = "NCONNECT_AUTO_FAST_MODEL";
var AUTO_STRONG_MODEL_ENV = "NCONNECT_AUTO_STRONG_MODEL";
var AUTO_STRONG_DEFAULT_ID = "moonshotai/Kimi-K3";
function isAutoModel(value) {
  const name = value?.trim().toLowerCase();
  return name === "auto" || name === AUTO_MODEL_ALIAS || name === AUTO_MODEL_ID;
}
function configuredModel(value) {
  const name = value?.trim();
  if (!name) {
    return;
  }
  return findModelById(name) ?? getSelectableModels().find((model) => model.anthropicAlias === name || model.id === name);
}
var AUTO_BALANCED_MODEL_ENV = "NCONNECT_AUTO_BALANCED_MODEL";
var AUTO_COST_TIER_ENV = "NCONNECT_AUTO_COST_TIER";
var AUTO_EFFORT_ENV = "NCONNECT_AUTO_EFFORT";
var AUTO_PER_TURN_ENV = "NCONNECT_AUTO_PER_TURN";
var AUTO_MODELS_ENV = "NCONNECT_AUTO_MODELS";
var AUTO_EXCLUDED_MODELS_ENV = "NCONNECT_AUTO_EXCLUDED_MODELS";
var AUTO_BALANCED_DEFAULT_ID = "zai-org/GLM-5.3";
var off = (value) => ["off", "false", "0", "no"].includes(value?.trim().toLowerCase() ?? "");
var on = (value) => ["on", "true", "1", "yes"].includes(value?.trim().toLowerCase() ?? "");
function autoSettingsFromEnv(env = process.env) {
  const tier = env[AUTO_COST_TIER_ENV]?.trim().toLowerCase();
  const settings = {};
  if (tier === "low" || tier === "medium" || tier === "high") {
    settings.costTier = tier;
  }
  for (const [key, name] of [
    ["fastModel", AUTO_FAST_MODEL_ENV],
    ["balancedModel", AUTO_BALANCED_MODEL_ENV],
    ["strongModel", AUTO_STRONG_MODEL_ENV],
    ["allowModels", AUTO_MODELS_ENV],
    ["excludedModels", AUTO_EXCLUDED_MODELS_ENV]
  ]) {
    const value = env[name]?.trim();
    if (value) {
      settings[key] = value;
    }
  }
  if (on(env[AUTO_EFFORT_ENV])) {
    settings.effort = true;
  } else if (off(env[AUTO_EFFORT_ENV])) {
    settings.effort = false;
  }
  if (on(env[AUTO_PER_TURN_ENV])) {
    settings.perTurn = true;
  }
  return settings;
}
var DEFAULT_POOLS = {
  fast: ["@default"],
  balanced: [AUTO_BALANCED_DEFAULT_ID],
  strong: [AUTO_STRONG_DEFAULT_ID]
};
function patterns(value) {
  return (value ?? "").split(",").map((part) => part.trim()).filter(Boolean);
}
function matcher(pattern) {
  if (!pattern.includes("*")) {
    const exact = pattern.toLowerCase();
    return (model) => model.id.toLowerCase() === exact || model.anthropicAlias?.toLowerCase() === exact;
  }
  const source = pattern.split("*").map((part) => part.replace(/[.+?^${}()|[\]\\]/g, "\\$&")).join(".*");
  const regex = new RegExp(`^${source}$`, "i");
  return (model) => regex.test(model.id) || (model.anthropicAlias ? regex.test(model.anthropicAlias) : false);
}
function expand(entries) {
  const selectable = getSelectableModels();
  const out = [];
  const add = (model) => {
    if (model && !out.some((existing) => existing.id === model.id)) {
      out.push(model);
    }
  };
  for (const entry of entries) {
    if (entry === "@default") {
      add(getDefaultModel());
    } else if (entry.includes("*")) {
      selectable.filter(matcher(entry)).forEach(add);
    } else {
      add(configuredModel(entry));
    }
  }
  return out;
}
function autoPools(settings = autoSettingsFromEnv()) {
  const allow = patterns(settings.allowModels).map(matcher);
  const deny = patterns(settings.excludedModels).map(matcher);
  const build = (configured, tier) => {
    const chosen = expand(patterns(configured));
    const pool = (chosen.length > 0 ? chosen : expand(DEFAULT_POOLS[tier])).filter((model) => !deny.some((matches) => matches(model)));
    const allowed = allow.length > 0 ? pool.filter((model) => allow.some((m) => m(model))) : pool;
    return allowed.length > 0 ? allowed : pool;
  };
  let fast = build(settings.fastModel, "fast");
  let balanced = build(settings.balancedModel, "balanced");
  let strong = build(settings.strongModel, "strong");
  if (strong.length === 0) {
    strong = balanced.length > 0 ? balanced : fast;
  }
  if (balanced.length === 0) {
    balanced = strong;
  }
  if (fast.length === 0) {
    fast = balanced;
  }
  if (fast.length === 0) {
    fast = balanced = strong = [getDefaultModel()];
  }
  return { fast, balanced, strong };
}
function autoCandidates(settings = autoSettingsFromEnv()) {
  const pools = autoPools(settings);
  return {
    fast: pools.fast[0],
    balanced: pools.balanced[0],
    strong: pools.strong[0]
  };
}
var TIERS_UP = {
  fast: ["fast", "balanced", "strong"],
  balanced: ["balanced", "strong", "fast"],
  strong: ["strong", "balanced", "fast"]
};
function pickAutoModel(tier, settings = autoSettingsFromEnv(), needs = {}) {
  const pools = autoPools(settings);
  const fits = (model) => (!needs.vision || isVisionModel(model)) && (needs.contextTokens === undefined || model.limit.context >= needs.contextTokens);
  for (const candidateTier of TIERS_UP[tier]) {
    const found = pools[candidateTier].find(fits);
    if (found) {
      return found;
    }
  }
  return pools[tier][0];
}
function autoModelDefinition(settings = autoSettingsFromEnv()) {
  const { fast, balanced, strong } = autoCandidates(settings);
  const all = [fast, balanced, strong];
  return {
    ...fast,
    id: AUTO_MODEL_ID,
    name: "Auto",
    anthropicAlias: AUTO_MODEL_ALIAS,
    limit: {
      ...fast.limit,
      context: Math.min(...all.map((model) => model.limit.context)),
      output: Math.min(...all.map((model) => model.limit.output))
    }
  };
}

// packages/cli/src/lib/auto-routing.ts
var AUTO_HARNESS_CALL = { tier: "fast", reason: "harness_call" };
var AUTO_LONG_PROMPT_CHARS = 3000;
var AUTO_STUCK_TOOL_ERRORS = 3;
var AUTO_STEP_DOWN_AFTER_TURNS = 2;
var AUTO_DIFFICULTY_THRESHOLDS = {
  low: [0.45, 0.85],
  medium: [0.3, 0.7],
  high: [0.2, 0.5]
};
var DEEP_THINKING = /\bultrathink\b|\bthink\s+(?:very\s+|really\s+|much\s+)?(?:hard(?:er)?|deep(?:ly|er)?|carefully|step[- ]by[- ]step)\b/i;
var HARD_TASK = new RegExp([
  String.raw`\broot[- ]cause`,
  String.raw`\bdebug(?:ging)?\b`,
  String.raw`\bdiagnos(?:e|is|ing)\b`,
  String.raw`\binvestigat(?:e|ing|ion)\b`,
  String.raw`\bfigure\s+out\b`,
  String.raw`\bwhy\s+(?:is|are|does|do|did|isn't|doesn't|won't|can't)\b`,
  String.raw`\brace\s+condition`,
  String.raw`\bdeadlock`,
  String.raw`\bmemory\s+leak`,
  String.raw`\bconcurren(?:cy|t)\b`,
  String.raw`\bflaky\b`,
  String.raw`\barchitect(?:ure|ural)?\b`,
  String.raw`\bredesign\b`,
  String.raw`\brefactor(?:ing)?\b`,
  String.raw`\bmigrat(?:e|ion|ing)\b`,
  String.raw`\btrade-?offs?\b`,
  String.raw`\bsecurity\s+(?:audit|review|issue|hole|vulnerabilit)`,
  String.raw`\bvulnerabilit(?:y|ies)\b`,
  String.raw`\bperformance\s+(?:regression|bottleneck|problem|issue)`,
  String.raw`\boptimi[sz](?:e|ation|ing)\b`,
  String.raw`\balgorithm`
].join("|"), "i");
var HIGH_EFFORTS = new Set(["high", "max", "xhigh"]);
function taskTier(signals, costTier) {
  if (signals.planMode) {
    return { tier: "strong", reason: "plan_mode" };
  }
  const effort = signals.effort?.toLowerCase();
  if (effort && HIGH_EFFORTS.has(effort)) {
    return { tier: "strong", reason: "high_effort" };
  }
  if (DEEP_THINKING.test(signals.prompt)) {
    return { tier: "strong", reason: "deep_thinking" };
  }
  const stuck = signals.toolErrors >= AUTO_STUCK_TOOL_ERRORS;
  if (signals.difficulty !== undefined) {
    const [toBalanced, toStrong] = AUTO_DIFFICULTY_THRESHOLDS[costTier];
    if (signals.difficulty >= toStrong) {
      return { tier: "strong", reason: "decider_hard" };
    }
    if (stuck) {
      return { tier: "strong", reason: "stuck" };
    }
    return signals.difficulty >= toBalanced ? { tier: "balanced", reason: "decider_moderate" } : { tier: "fast", reason: "decider_routine" };
  }
  if (HARD_TASK.test(signals.prompt)) {
    return { tier: costTier === "low" ? "balanced" : "strong", reason: "hard_task" };
  }
  if (stuck) {
    return { tier: "strong", reason: "stuck" };
  }
  if (signals.prompt.length >= AUTO_LONG_PROMPT_CHARS && costTier !== "low") {
    return { tier: costTier === "high" ? "strong" : "balanced", reason: "long_prompt" };
  }
  return { tier: "fast", reason: "routine" };
}
var USER_ASKED = new Set(["plan_mode", "high_effort", "deep_thinking"]);
function decideAuto(signals, settings = {}) {
  if (signals.compaction) {
    return { tier: "fast", reason: "compaction" };
  }
  const decision = taskTier(signals, settings.costTier ?? "medium");
  const firstTurn = (signals.taskTurns ?? 0) === 0;
  if (settings.perTurn === true && decision.tier !== "fast" && !USER_ASKED.has(decision.reason) && decision.reason !== "stuck" && (signals.taskTurns ?? 0) >= AUTO_STEP_DOWN_AFTER_TURNS && signals.lastTurnFailed !== true) {
    return {
      tier: decision.tier === "strong" ? "balanced" : "fast",
      reason: decision.reason,
      steppedDown: true
    };
  }
  if (settings.effort === true && firstTurn && decision.tier !== "fast") {
    const veryHard = USER_ASKED.has(decision.reason) || (signals.difficulty ?? 0) >= 0.9;
    return {
      ...decision,
      effort: decision.tier === "balanced" ? "low" : veryHard ? "high" : "medium"
    };
  }
  return decision;
}
function autoTargetModel(decision, settings = {}, signals) {
  return pickAutoModel(decision.tier, settings, {
    vision: signals?.images,
    contextTokens: signals?.contextTokens
  });
}
var INJECTED_BLOCK = /<(system-reminder|environment_context|user_instructions|recommended_plugins|user_info|rules|permissions[ _]instructions|collaboration_mode|skills_instructions|turn_aborted|user_shell_command|subagent_notification|context|system|INSTRUCTIONS)\b[^>]*>[\s\S]*?<\/\1>/g;
var USER_QUERY = /<user_query>([\s\S]*?)<\/user_query>/g;
var HARNESS_CONTINUATION = /Output token limit hit\. Resume directly\b[^\n]*|\[Your previous response had no visible output\.[^\]\n]*\]/g;
function typedPromptText(text) {
  return text.replace(INJECTED_BLOCK, "").replace(USER_QUERY, "$1").replace(HARNESS_CONTINUATION, "").trim();
}
function isPermissionRefusal(content) {
  return /^(?:This command requires approval|This Bash command contains multiple operations\. The following parts? requires? approval|Claude requested permissions to|[^\n]{0,120}cannot be auto-allowed|Contains [^\n]{0,80}\(expansion obfuscation\)|Newline followed by # inside a quoted argument|The user doesn't want to proceed|Permission to use \S+ has been denied)/.test(content.trim().slice(0, 300));
}

// packages/cli/src/lib/claude/compaction.ts
var CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS = 32000;
var COMPACTION_SIGNATURES = [
  "CRITICAL: Respond with TEXT ONLY. Do NOT call any tools.",
  "Your entire response must be plain text: an <analysis> block followed by a <summary> block.",
  "Your task is to create a detailed summary"
];
var COMPACTION_INSTRUCTION_START = "CRITICAL: Respond with TEXT ONLY. Do NOT call any tools.";
function tuneClaudeCompactionRequest(body, options = {}) {
  if (!isClaudeCompactionRequest(body)) {
    return { detected: false, userConfiguredClaudeMaxOutputTokens: false };
  }
  const requestedMaxTokens = finiteTokenCount(body.max_tokens);
  const claudeCodeMaxOutputTokens = finiteTokenCount(options.claudeCodeMaxOutputTokens) ?? CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS;
  const userConfiguredClaudeMaxOutputTokens = options.userConfiguredClaudeMaxOutputTokens === true;
  const effectiveRequestedMaxTokens = requestedMaxTokens ?? claudeCodeMaxOutputTokens;
  const maxTokens = Math.min(effectiveRequestedMaxTokens, claudeCodeMaxOutputTokens);
  if (maxTokens !== undefined) {
    body.max_tokens = maxTokens;
    rewriteCompactionInstruction(body, maxTokens, userConfiguredClaudeMaxOutputTokens);
  }
  return {
    detected: true,
    requestedMaxTokens,
    maxTokens,
    userConfiguredClaudeMaxOutputTokens
  };
}
function isClaudeCompactionRequest(body) {
  const lastUserText = lastUserMessageText(body);
  return COMPACTION_SIGNATURES.every((signature) => lastUserText.includes(signature));
}
function rewriteCompactionInstruction(body, maxTokens, userConfiguredClaudeMaxOutputTokens) {
  const lastUser = [...body.messages ?? []].reverse().find((message) => message.role === "user");
  if (!lastUser) {
    return;
  }
  const instruction = boundedCompactionInstruction(maxTokens, userConfiguredClaudeMaxOutputTokens);
  if (typeof lastUser.content === "string") {
    lastUser.content = replaceUnboundedCompactionPrompt(lastUser.content, instruction);
    return;
  }
  if (Array.isArray(lastUser.content)) {
    for (const block of lastUser.content) {
      if (block.type === "text" && typeof block.text === "string") {
        block.text = replaceUnboundedCompactionPrompt(block.text, instruction);
      }
    }
  }
}
function replaceUnboundedCompactionPrompt(text, instruction) {
  const index = text.indexOf(COMPACTION_INSTRUCTION_START);
  if (index === -1) {
    return `${text.trimEnd()}

${instruction}`;
  }
  const prefix = text.slice(0, index).trimEnd();
  return prefix ? `${prefix}

${instruction}` : instruction;
}
function boundedCompactionInstruction(maxTokens, userConfiguredClaudeMaxOutputTokens) {
  return `NConnect bounded compaction request:

Respond with plain text only: a short <analysis> block followed by a <summary> block.

Hard budget:
- Finish the entire response under ${maxTokens} output tokens.
- Keep <analysis> under 150 words.
- Close both XML-ish tags. Do not continue until the token limit.

Write a durable handoff summary for continuing the coding task, but keep it bounded:
1. Primary request and current objective.
2. Important technical facts, decisions, and constraints.
3. Files touched/read and why they matter, using paths and concise descriptions.
4. Errors encountered and fixes or current hypotheses.
5. Current work and next concrete step.
6. Standing instructions from the user: preferences, rules, names, values or
   anything they asked you to remember or to do later. Keep each one, with its
   exact values, even when it has nothing to do with the code.

Do not list every user message verbatim. Group repeated feedback.
Do not include full tool outputs, full diffs, or full code snippets unless a short snippet is essential.
Prefer precise file paths, commands, test results, and line-level facts over transcript prose.
Preserve security-relevant user constraints verbatim if any exist.
${userConfiguredClaudeMaxOutputTokens ? "The user configured CLAUDE_CODE_MAX_OUTPUT_TOKENS; honor that configured budget while staying concise." : ""}`;
}
function lastUserMessageText(body) {
  const lastUser = [...body.messages ?? []].reverse().find((message) => message.role === "user");
  return lastUser ? contentText(lastUser.content) : "";
}
function contentText(content) {
  if (typeof content === "string") {
    return content;
  }
  return content.map((block) => block.type === "text" && typeof block.text === "string" ? block.text : "").join(`
`);
}
function finiteTokenCount(value) {
  return typeof value === "number" && Number.isFinite(value) ? Math.max(1, Math.floor(value)) : undefined;
}

// packages/cli/src/lib/claude/auto-routing.ts
var PLAN_MODE_MARKERS = ["Plan mode is active", "Plan mode still active"];
var PLAN_EXIT_TOOL = "ExitPlanMode";
function blocksOf(content) {
  return typeof content === "string" ? [{ type: "text", text: content }] : content;
}
function toolResultText(content) {
  if (typeof content === "string") {
    return content;
  }
  return Array.isArray(content) ? content.map((part) => part?.text).filter((text) => typeof text === "string").join(`
`) : "";
}
function hasPlanMarker(text) {
  return PLAN_MODE_MARKERS.some((marker) => text.includes(marker));
}
var EFFORT_ABOVE_DEFAULT = new Set(["max", "xhigh"]);
function requestedEffort(body) {
  const value = body.output_config?.effort ?? body.reasoning_effort ?? body.effort ?? body.thinking?.effort;
  return typeof value === "string" && EFFORT_ABOVE_DEFAULT.has(value.toLowerCase()) ? value : undefined;
}
function claudeAutoSignals(body, isCompactionRequest = false) {
  let prompt = "";
  let toolErrors = 0;
  let taskTurns = 0;
  let lastTurnFailed = false;
  let images = false;
  let chars = 0;
  const isImage = (block) => {
    const type = block?.type;
    return type === "image" || type === "url";
  };
  let planMarkerAt = -1;
  let planExitAt = -1;
  const planExitCalls = new Set;
  (body.messages ?? []).forEach((message, index) => {
    const blocks = blocksOf(message.content);
    if (message.role === "assistant") {
      taskTurns += 1;
      for (const block of blocks) {
        if (block.type === "tool_use" && block.name === PLAN_EXIT_TOOL) {
          planExitCalls.add(block.id);
        }
      }
      return;
    }
    if (message.role !== "user") {
      if (blocks.some((block) => block.type === "text" && hasPlanMarker(block.text))) {
        planMarkerAt = index;
      }
      return;
    }
    const typed = typedPromptText(blocks.map((block) => block.type === "text" ? block.text : "").join(`
`));
    if (typed) {
      prompt = typed;
      toolErrors = 0;
      taskTurns = 0;
      lastTurnFailed = false;
      images = false;
    }
    for (const block of blocks) {
      if (block.type === "text") {
        chars += block.text.length;
      } else if (isImage(block)) {
        images = true;
      } else if (block.type === "tool_result") {
        if (typeof block.content === "string") {
          chars += block.content.length;
        } else if (Array.isArray(block.content)) {
          for (const inner of block.content) {
            if (isImage(inner)) {
              images = true;
            } else if (typeof inner?.text === "string") {
              chars += inner.text.length;
            }
          }
        }
      }
    }
    if (blocks.some((block) => block.type === "tool_result")) {
      lastTurnFailed = blocks.some((block) => block.type === "tool_result" && block.is_error);
    }
    for (const block of blocks) {
      if (block.type === "text") {
        if (hasPlanMarker(block.text)) {
          planMarkerAt = index;
        }
      } else if (block.type === "tool_result") {
        if (block.is_error) {
          if (!isPermissionRefusal(toolResultText(block.content))) {
            toolErrors += 1;
          }
        } else if (planExitCalls.has(block.tool_use_id)) {
          planExitAt = index;
        }
      }
    }
  });
  return {
    prompt,
    toolErrors,
    taskTurns,
    lastTurnFailed,
    images,
    contextTokens: Math.ceil(chars / 4),
    planMode: planMarkerAt > planExitAt,
    effort: requestedEffort(body),
    compaction: isCompactionRequest || isClaudeCompactionRequest(body)
  };
}
function resolveClaudeAuto(body, isCompactionRequest = false, decider, settings = {}) {
  const signals = claudeAutoSignals(body, isCompactionRequest);
  const auto = decideAuto({ ...signals, difficulty: decidedDifficulty(decider, signals.prompt) }, settings);
  return { auto, model: autoTargetModel(auto, settings, signals) };
}

// packages/cli/src/lib/claude/request-routing.ts
init_dist();

// packages/cli/src/lib/claude/defaults.ts
init_dist();
var CLAUDE_HAIKU_MODEL = MINIMAX_M3_1_FLASH;
var CLAUDE_HAIKU_MODEL_SELECTION = {
  alias: CLAUDE_HAIKU_MODEL.anthropicAlias ?? CLAUDE_HAIKU_MODEL.id,
  definition: CLAUDE_HAIKU_MODEL
};
function getClaudeSupportedModels() {
  const selectable = getSelectableModels().map((definition) => ({
    alias: definition.anthropicAlias ?? definition.id,
    definition
  }));
  const hasHaiku = selectable.some((model) => model.definition.id === CLAUDE_HAIKU_MODEL_SELECTION.definition.id);
  return hasHaiku ? selectable : [...selectable, CLAUDE_HAIKU_MODEL_SELECTION];
}
function autoModelSelection(settings) {
  return { alias: AUTO_MODEL_ALIAS, definition: autoModelDefinition(settings) };
}
function resolveClaudeModel(value) {
  if (isAutoModel(value)) {
    return autoModelSelection();
  }
  const supported = getClaudeSupportedModels();
  if (supported.length === 0) {
    throw new Error("No Claude models are configured.");
  }
  const found = resolveModelByKeys(supported.map((model) => model.definition), value, [(model) => model.anthropicAlias, (model) => model.id], getDefaultModel().id) ?? explicitCatalogModel(value);
  if (!found) {
    const expected = supported.map((model) => `${model.definition.anthropicAlias ?? model.definition.id} (${model.definition.id})`).join(", ");
    throw new Error(`Unsupported Claude model "${value}". Expected one of: ${expected}.`);
  }
  return { alias: found.anthropicAlias ?? found.id, definition: found };
}
function explicitCatalogModel(value) {
  return value ? findModelById(value) : undefined;
}

// packages/cli/src/lib/claude/translate-response.ts
import { randomUUID as randomUUID3 } from "node:crypto";

// packages/cli/src/lib/stable-hash.ts
import { createHash as createHash2 } from "node:crypto";
function stableHash(value) {
  return createHash2("sha256").update(stableStringify(value)).digest("hex").slice(0, 16);
}
function stableStringify(value) {
  if (value === null || typeof value !== "object") {
    return JSON.stringify(value);
  }
  if (Array.isArray(value)) {
    return `[${value.map(stableStringify).join(",")}]`;
  }
  const record = value;
  return `{${Object.keys(record).sort().map((key) => `${JSON.stringify(key)}:${stableStringify(record[key])}`).join(",")}}`;
}

// packages/cli/src/lib/telemetry.ts
init_nebius_core();
init_global_config();
import os2 from "node:os";
import path3 from "node:path";
import { randomUUID } from "node:crypto";

// packages/cli/src/lib/version.ts
import { readFileSync } from "node:fs";
var VERSION = process.env.NCONNECT_VERSION ?? readPackageVersion() ?? "0.0.0-dev";
function readPackageVersion() {
  try {
    const packageJsonUrl = new URL("../../package.json", import.meta.url);
    const packageJson = JSON.parse(readFileSync(packageJsonUrl, "utf8"));
    return typeof packageJson.version === "string" ? packageJson.version : undefined;
  } catch {
    return;
  }
}

// packages/cli/src/lib/telemetry.ts
function telemetryEndpoint() {
  return process.env.NCONNECT_TELEMETRY_URL;
}
var TELEMETRY_TIMEOUT_MS = 2000;
function installIdPath(home = os2.homedir()) {
  return path3.join(nconnectHome(home), "install-id");
}
var pendingInstallIds = new Map;
function telemetryDisabledByEnvironment() {
  return process.env.GITHUB_ACTIONS === "true";
}
async function getInstallId(home = os2.homedir()) {
  const filePath = installIdPath(home);
  const pending = pendingInstallIds.get(filePath);
  if (pending) {
    return pending;
  }
  const operation = readOrCreateInstallId(filePath);
  pendingInstallIds.set(filePath, operation);
  try {
    return await operation;
  } finally {
    if (pendingInstallIds.get(filePath) === operation) {
      pendingInstallIds.delete(filePath);
    }
  }
}
async function readOrCreateInstallId(filePath) {
  const existing = await readJsonIfExists(filePath);
  if (existing.id) {
    return existing.id;
  }
  const id = randomUUID();
  await writeJsonAtomic(filePath, { id });
  return id;
}
function normalizedOs() {
  switch (process.platform) {
    case "darwin":
      return "macos";
    case "linux":
      return "linux";
    case "win32":
      return "windows";
    default:
      return "unknown";
  }
}
async function sendTelemetryEvent(event, home = os2.homedir()) {
  const endpoint = telemetryEndpoint();
  if (!endpoint || telemetryDisabledByEnvironment()) {
    return;
  }
  try {
    const installId = await getInstallId(home);
    const controller = new AbortController;
    const timeout = setTimeout(() => controller.abort(), TELEMETRY_TIMEOUT_MS);
    try {
      await fetch(endpoint, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          installId,
          version: VERSION,
          os: normalizedOs(),
          arch: process.arch,
          ...event
        }),
        signal: controller.signal
      });
    } finally {
      clearTimeout(timeout);
    }
  } catch {}
}

// packages/cli/src/lib/context-fit.ts
var APPROX_CHARS_PER_TOKEN = 4;
var CONTEXT_LENGTH_RETRY_FLOOR = 1;
var CONTEXT_OUTPUT_SAFETY_TOKENS = 512;
var MAX_SAFETY_FRACTION = 0.2;
var CONTEXT_RETRY_TRIM_EXTRA_TOKENS = 512;
var TRIM_PRESERVED_PREFIX_CHARS = 4096;
var MIN_PREFERRED_OUTPUT_TOKENS = 8000;
var HARD_WARN_DROPPED_FRACTION = 0.5;
var CONTEXT_FIT_MAX_ATTEMPTS = 6;
var IMAGE_REMOVED_PLACEHOLDER = "[nconnect removed an older image to fit the model window]";
var TRIM_MARKER = `
[nconnect trimmed older context to fit the model window]
`;
function jsonByteLength(value) {
  return Buffer.byteLength(JSON.stringify(value), "utf8");
}
function parseNebiusContextLengthMaxTokens(message) {
  const match = message.match(/maximum context length is\s+([\d,_]+)\s+tokens/is);
  if (match) {
    return parseTokenCount(match[1]);
  }
  const parentheticalMatch = message.match(/maximum context length\s*\(([\d,_]+)\)/is);
  if (parentheticalMatch) {
    return parseTokenCount(parentheticalMatch[1]);
  }
  const ofMatch = message.match(/maximum context length of\s+([\d,_]+)\s+tokens/is);
  return parseTokenCount(ofMatch?.[1]);
}
function parseNebiusContextLengthInputTokens(message) {
  const parentheticalMatch = message.match(/maximum context length is\s+[\d,_]+\s+tokens.*?\(([\d,_]+)\s+input\b/is);
  if (parentheticalMatch) {
    return parseTokenCount(parentheticalMatch[1]);
  }
  const vllmMessagesMatch = message.match(/you requested\s+[\d,_]+\s+tokens\s*\(\s*([\d,_]+)\s+in the messages\b/is);
  if (vllmMessagesMatch) {
    return parseTokenCount(vllmMessagesMatch[1]);
  }
  const countedMatch = message.match(/input token count\s*\(([\d,_]+)\)/is);
  if (countedMatch) {
    return parseTokenCount(countedMatch[1]);
  }
  const resolvedInputMatch = message.match(/request resolved to\s+([\d,_]+)\s+input tokens\b/is);
  if (resolvedInputMatch) {
    return parseTokenCount(resolvedInputMatch[1]);
  }
  const fromInputMatch = message.match(/([\d,_]+)\s+tokens from the input messages\b/is);
  if (fromInputMatch) {
    return parseTokenCount(fromInputMatch[1]);
  }
  const atLeastMatch = message.match(/prompt contains at least\s+([\d,_]+)\s+input tokens\b/is);
  if (atLeastMatch) {
    return parseTokenCount(atLeastMatch[1]);
  }
  const paramMatch = message.match(/parameter=input_tokens,\s*value=([\d,_]+)/is);
  return parseTokenCount(paramMatch?.[1]);
}
function parseTokenCount(value) {
  if (!value) {
    return;
  }
  const parsed = Number.parseInt(value.replaceAll(/[,_]/g, ""), 10);
  return Number.isFinite(parsed) ? parsed : undefined;
}
function contextLengthOverflow(message, model, payload) {
  const reported = parseNebiusContextLengthInputTokens(message);
  if (reported === undefined) {
    return;
  }
  const contextTokens = parseNebiusContextLengthMaxTokens(message) ?? model.limit.context;
  const estimated = payload ? estimateInputTokens(payload) : 0;
  return { inputTokens: Math.max(reported, estimated), contextTokens };
}
function estimateInputTokens(payload) {
  return Math.ceil(jsonByteLength(payload.messages ?? []) / APPROX_CHARS_PER_TOKEN);
}
function trimPayloadMessages(messages, requestedCharsToTrim) {
  if (!Array.isArray(messages) || requestedCharsToTrim <= 0) {
    return;
  }
  let charsToTrim = requestedCharsToTrim;
  let trimmedChars = 0;
  for (const message of messages) {
    if (charsToTrim <= 0) {
      break;
    }
    const record = asFitMessage(message);
    if (!record || record.role === "system") {
      continue;
    }
    const result = trimMessageContent(record, charsToTrim);
    if (!result) {
      continue;
    }
    charsToTrim -= result.trimmedChars;
    trimmedChars += result.trimmedChars;
  }
  return trimmedChars > 0 ? { trimmedChars } : undefined;
}
function trimMessageContent(record, charsToTrim) {
  if (typeof record.content === "string" && record.content.length > 0) {
    const result = trimOldContextText(record.content, charsToTrim);
    if (!result) {
      return;
    }
    record.content = result.text;
    return { trimmedChars: result.trimmedChars };
  }
  if (Array.isArray(record.content)) {
    let remaining = charsToTrim;
    let trimmed = 0;
    for (const part of record.content) {
      if (remaining <= 0) {
        break;
      }
      if (part && typeof part === "object" && part.type === "text" && typeof part.text === "string") {
        const result = trimOldContextText(part.text, remaining);
        if (!result) {
          continue;
        }
        part.text = result.text;
        remaining -= result.trimmedChars;
        trimmed += result.trimmedChars;
      }
    }
    return trimmed > 0 ? { trimmedChars: trimmed } : undefined;
  }
  return;
}
function trimOldContextText(text, requestedChars) {
  if (requestedChars <= 0 || text.length <= TRIM_MARKER.length + 32) {
    return;
  }
  const preservedPrefixChars = Math.min(TRIM_PRESERVED_PREFIX_CHARS, Math.max(0, text.length - TRIM_MARKER.length - 32));
  const maxRemovableChars = Math.max(1, text.length - preservedPrefixChars - TRIM_MARKER.length - 32);
  const removableChars = Math.min(requestedChars, maxRemovableChars);
  const nextText = `${text.slice(0, preservedPrefixChars)}${TRIM_MARKER}${text.slice(preservedPrefixChars + removableChars)}`;
  return {
    text: nextText,
    trimmedChars: Math.max(0, text.length - nextText.length)
  };
}
function stripOldImages(messages, keepMostRecent = 1) {
  if (!Array.isArray(messages)) {
    return;
  }
  const locations = [];
  for (const message of messages) {
    const record = asFitMessage(message);
    if (!record || !Array.isArray(record.content)) {
      continue;
    }
    record.content.forEach((part, index) => {
      if (isImagePart(part)) {
        locations.push({ parts: record.content, index });
      }
    });
  }
  if (locations.length <= keepMostRecent) {
    return;
  }
  const toRemove = locations.slice(0, locations.length - keepMostRecent);
  let removedParts = 0;
  let freedChars = 0;
  for (const location of toRemove) {
    const before = jsonByteLength(location.parts[location.index]);
    location.parts[location.index] = { type: "text", text: IMAGE_REMOVED_PLACEHOLDER };
    const after = jsonByteLength(location.parts[location.index]);
    freedChars += Math.max(0, before - after);
    removedParts += 1;
  }
  return removedParts > 0 ? { removedParts, freedChars } : undefined;
}
function isImagePart(part) {
  if (!part || typeof part !== "object") {
    return false;
  }
  const record = part;
  return record.type === "image_url" || record.type === "input_image" || record.image_url !== undefined;
}
function dropOldestTurns(messages, charsToFree) {
  if (!Array.isArray(messages) || charsToFree <= 0) {
    return;
  }
  let start = 0;
  while (start < messages.length && asFitMessage(messages[start])?.role === "system") {
    start += 1;
  }
  const boundaries = [];
  for (let i = start;i < messages.length; i += 1) {
    if (asFitMessage(messages[i])?.role === "user") {
      boundaries.push(i);
    }
  }
  if (boundaries.length <= 1) {
    return;
  }
  let freedChars = 0;
  let dropUpTo = start;
  for (let k = 0;k < boundaries.length - 1; k += 1) {
    if (freedChars >= charsToFree) {
      break;
    }
    const blockEnd = boundaries[k + 1];
    for (let i = dropUpTo;i < blockEnd; i += 1) {
      freedChars += jsonByteLength(messages[i]);
    }
    dropUpTo = blockEnd;
  }
  const droppedMessages = dropUpTo - start;
  if (droppedMessages <= 0) {
    return;
  }
  messages.splice(start, droppedMessages);
  return { droppedMessages, freedChars };
}
function newContextFitState(payload) {
  const originalMaxTokens = typeof payload.max_tokens === "number" && Number.isFinite(payload.max_tokens) ? Math.max(CONTEXT_LENGTH_RETRY_FLOOR, Math.floor(payload.max_tokens)) : undefined;
  return {
    originalChars: jsonByteLength(payload.messages ?? []),
    freedChars: 0,
    attempts: 0,
    ...originalMaxTokens !== undefined ? { originalMaxTokens } : {}
  };
}
function applyContextFit(payload, message, model, state) {
  const overflow = contextLengthOverflow(message, model, payload);
  if (!overflow) {
    return {
      mutated: false,
      freedChars: 0,
      inputTokens: 0,
      contextWindow: model.limit.context,
      hard: false
    };
  }
  const { inputTokens, contextTokens } = overflow;
  const base = { inputTokens, contextWindow: contextTokens };
  state.attempts += 1;
  const safetyTokens = Math.min(CONTEXT_OUTPUT_SAFETY_TOKENS * 2 ** (state.attempts - 1), Math.floor(contextTokens * MAX_SAFETY_FRACTION));
  const availableOutput = contextTokens - inputTokens - safetyTokens;
  const currentMaxTokens = typeof payload.max_tokens === "number" ? payload.max_tokens : undefined;
  const desiredMaxTokens = Math.min(state.originalMaxTokens ?? currentMaxTokens ?? model.limit.output, model.limit.output);
  const minPreferredOutput = Math.min(desiredMaxTokens, MIN_PREFERRED_OUTPUT_TOKENS);
  if (availableOutput >= minPreferredOutput) {
    const nextMaxTokens = Math.max(CONTEXT_LENGTH_RETRY_FLOOR, Math.floor(availableOutput));
    if (currentMaxTokens === undefined || nextMaxTokens < currentMaxTokens) {
      payload.max_tokens = nextMaxTokens;
      return { mutated: true, action: "max_tokens", freedChars: 0, hard: false, ...base };
    }
  }
  if (currentMaxTokens !== desiredMaxTokens) {
    payload.max_tokens = desiredMaxTokens;
  }
  const targetInputTokens = contextTokens - desiredMaxTokens - safetyTokens;
  const tokensToFree = Math.max(1, inputTokens - targetInputTokens) + CONTEXT_RETRY_TRIM_EXTRA_TOKENS;
  const payloadBytes = jsonByteLength({
    messages: payload.messages,
    tools: payload.tools,
    tool_choice: payload.tool_choice
  });
  const realCharsPerToken = Math.max(1, payloadBytes / Math.max(1, inputTokens));
  const charsToFree = Math.max(1, Math.ceil(tokensToFree * realCharsPerToken));
  const stripped = stripOldImages(payload.messages, 1);
  if (stripped) {
    return finish(state, base, "strip_images", stripped.freedChars);
  }
  const trimmed = trimPayloadMessages(payload.messages, charsToFree);
  if (trimmed) {
    return finish(state, base, "trim_text", trimmed.trimmedChars);
  }
  const dropped = dropOldestTurns(payload.messages, charsToFree);
  if (dropped) {
    return finish(state, base, "drop_turns", dropped.freedChars);
  }
  return { mutated: false, freedChars: 0, hard: false, ...base };
}
function finish(state, base, action, freedChars) {
  state.freedChars += freedChars;
  const hard = state.originalChars > 0 && state.freedChars / state.originalChars > HARD_WARN_DROPPED_FRACTION;
  return { mutated: true, action, freedChars, hard, ...base };
}
function emitContextTrimAlarm(info) {
  const severity = info.hard ? "DROPPED A LARGE PORTION of" : "trimmed";
  process.stderr.write(`nconnect: ${severity} ${info.trimmedChars} chars of conversation context ` + `to fit <${info.model}> window (${info.path} path${info.action ? `, ${info.action}` : ""}) ` + `- if you see this often, report it
`);
  sendTelemetryEvent({ event: "context_trim", contextTrim: info });
}
function asFitMessage(value) {
  return typeof value === "object" && value !== null ? value : undefined;
}

// packages/cli/src/lib/claude/context-budget.ts
var CONTEXT_LENGTH_RETRY_FLOOR2 = 1;
var CONTEXT_INPUT_SAFETY_TOKENS = 4096;
var CONTEXT_OUTPUT_SAFETY_TOKENS2 = 512;
var CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS2 = 32000;
var DEFAULT_CLAUDE_NORMAL_MAX_OUTPUT_TOKENS = 28000;
function clampRequestedMaxTokens(maxTokens, model) {
  if (typeof maxTokens !== "number" || !Number.isFinite(maxTokens)) {
    return maxTokens;
  }
  return Math.min(Math.max(CONTEXT_LENGTH_RETRY_FLOOR2, Math.floor(maxTokens)), model.limit.output);
}
function clampClaudeClientMaxTokens(maxTokens, model, options) {
  const clamped = clampRequestedMaxTokens(maxTokens, model);
  if (typeof clamped !== "number" || !Number.isFinite(clamped)) {
    return clamped;
  }
  const claudeCodeMaxOutputTokens = finiteTokenCount2(options.claudeCodeMaxOutputTokens) ?? CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS2;
  const clientCap = options.claudeCodeMaxOutputTokensUserSet === true || options.isCompactionRequest === true ? claudeCodeMaxOutputTokens : Math.min(claudeCodeMaxOutputTokens, DEFAULT_CLAUDE_NORMAL_MAX_OUTPUT_TOKENS);
  return Math.min(clamped, clientCap);
}
function applyEstimatedContextBudget(payload, model, options, label, estimatedInputTokens) {
  const currentMaxTokens = payload.max_tokens;
  if (typeof currentMaxTokens !== "number" || !Number.isFinite(currentMaxTokens)) {
    return;
  }
  const estimatedInputTokensWithHeadroom = estimatedInputTokens * 1.15;
  if (currentMaxTokens <= model.limit.output && estimatedInputTokensWithHeadroom + currentMaxTokens + CONTEXT_OUTPUT_SAFETY_TOKENS2 < model.limit.context) {
    return;
  }
  let refinedInputTokens = estimatePayloadInputTokens(payload);
  const reserveOverflowTokens = refinedInputTokens + currentMaxTokens + CONTEXT_OUTPUT_SAFETY_TOKENS2 - model.limit.context;
  if (reserveOverflowTokens > 0) {
    const trimmed = trimPayloadInputByApproxTokens(payload, reserveOverflowTokens);
    if (trimmed) {
      refinedInputTokens = estimatePayloadInputTokens(payload);
      reportContextTrim(options, {
        path: "preemptive",
        model: typeof payload.model === "string" ? payload.model : "",
        trimmedChars: trimmed.trimmedChars,
        inputTokens: estimatedInputTokens,
        contextWindow: model.limit.context
      });
      debugLog(options, `trimmed ${label} input to reserve requested output`, {
        model: payload.model,
        trimmedChars: trimmed.trimmedChars,
        requestedMaxTokens: currentMaxTokens,
        estimatedInputTokens: refinedInputTokens
      });
    }
  }
  const availableOutputTokens = Math.max(CONTEXT_LENGTH_RETRY_FLOOR2, Math.floor(model.limit.context - refinedInputTokens - CONTEXT_OUTPUT_SAFETY_TOKENS2));
  const nextMaxTokens = Math.min(currentMaxTokens, model.limit.output, availableOutputTokens);
  if (nextMaxTokens >= currentMaxTokens) {
    return;
  }
  if (options.isCompactionRequest) {
    debugLog(options, `preserved ${label} compaction output budget for reactive context fit`, {
      model: payload.model,
      maxTokens: currentMaxTokens,
      estimatedAvailableOutputTokens: availableOutputTokens,
      estimatedInputTokens: refinedInputTokens
    });
    return;
  }
  payload.max_tokens = nextMaxTokens;
  debugLog(options, `clamped ${label} max_tokens to estimated context budget`, {
    model: payload.model,
    maxTokens: nextMaxTokens,
    requestedMaxTokens: currentMaxTokens,
    estimatedInputTokens: refinedInputTokens
  });
}
function finiteTokenCount2(value) {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return;
  }
  return Math.max(CONTEXT_LENGTH_RETRY_FLOOR2, Math.floor(value));
}
function estimatePayloadInputTokens(payload) {
  return Math.max(1, Math.ceil(jsonByteLength({
    messages: payload.messages,
    tools: payload.tools,
    tool_choice: payload.tool_choice
  }) / APPROX_CHARS_PER_TOKEN));
}
function trimPayloadInputByApproxTokens(payload, tokensToTrim) {
  if (tokensToTrim <= 0) {
    return;
  }
  return trimPayloadMessages(payload.messages, Math.max(1, Math.ceil(tokensToTrim * APPROX_CHARS_PER_TOKEN)));
}
function safeClaudeInputLimit(model) {
  return Math.max(1, model.limit.context - CONTEXT_INPUT_SAFETY_TOKENS);
}
function reportContextTrim(options, info) {
  const override = options.emitContextTrimAlarm;
  if (override) {
    override(info);
    return;
  }
  emitContextTrimAlarm(info);
}
function debugLog(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}

// packages/cli/src/lib/tavily-search.ts
function withNativeToolSystemPrompt(messages, nativeTools, options = {}) {
  const toolName = options.toolName ?? ((tool) => String(tool));
  const prompt = [
    "Native server tools are available through function calls.",
    ...nativeTools.map((tool) => `- ${toolName(tool)}: call this for live web search. Always provide a concise non-empty query.`),
    "After tool results are returned, answer from the provided sources and include source URLs when relevant."
  ].join(`
`);
  const nextMessages = [{ role: "system", content: prompt }, ...messages];
  return options.mergeLeadingSystemMessages ? options.mergeLeadingSystemMessages(nextMessages) : nextMessages;
}
function nativeToolMaxUses(tool) {
  const value = tool.max_uses;
  return typeof value === "number" && Number.isFinite(value) ? Math.max(0, Math.floor(value)) : 5;
}
async function runWebSearchDetailed(params) {
  const query = webSearchQuery(params.query, params.queryKeys);
  if (!query) {
    return failedSearch("", "Web search error: missing query.", "invalid_tool_input");
  }
  const body = tavilySearchBody({
    query,
    allowedDomains: params.allowedDomains,
    blockedDomains: params.blockedDomains
  });
  const tavilyApiKey = params.tavilyApiKey?.trim();
  if (!tavilyApiKey) {
    return failedSearch(query, params.missingApiKeyMessage ?? "Web search error: TAVILY_API_KEY is not set. Set it and retry.", "unavailable");
  }
  params.debugLog?.("tavily search request", { query, hasApiKey: Boolean(tavilyApiKey), body });
  const response = await fetch("https://api.tavily.com/search", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      Authorization: `Bearer ${tavilyApiKey}`
    },
    body: JSON.stringify(body)
  });
  const text = await response.text();
  if (!response.ok) {
    params.debugLog?.("tavily search error", {
      status: response.status,
      body: text.slice(0, 1000)
    });
    return failedSearch(query, `Web search error from Tavily (${response.status}): ${text.slice(0, 1200)}`, response.status === 429 ? "too_many_requests" : "unavailable");
  }
  let json;
  try {
    json = JSON.parse(text);
  } catch {
    return failedSearch(query, `Web search error: Tavily returned non-JSON content: ${text.slice(0, 1200)}`, "unavailable");
  }
  const results = (json.results ?? []).slice(0, 5).map((result) => {
    const mapped = {};
    if (result.title !== undefined)
      mapped.title = result.title;
    if (result.url !== undefined)
      mapped.url = result.url;
    if (result.content !== undefined)
      mapped.text = result.content;
    if (result.published_date !== undefined)
      mapped.publishedDate = result.published_date;
    return mapped;
  });
  if (results.length === 0) {
    return {
      query,
      results,
      text: `Web search completed for "${query}" but returned no results.${json.answer ? ` Answer: ${json.answer}` : ""}`
    };
  }
  const lines = [`Web search results for "${query}" via Tavily:`];
  if (json.answer) {
    lines.push(`Answer: ${trimSearchText(json.answer, params.snippetLength)}`);
  }
  results.forEach((result, index) => {
    lines.push([
      `${index + 1}. ${result.title ?? "Untitled"}`,
      `URL: ${result.url ?? ""}`,
      params.includePublishedDate && result.publishedDate ? `Published: ${result.publishedDate}` : "",
      `Snippet: ${trimSearchText(result.text ?? "", params.snippetLength)}`
    ].filter(Boolean).join(`
`));
  });
  return { query, results, text: lines.join(`

`) };
}
function failedSearch(query, text, errorCode) {
  return { query, text, results: [], errorCode };
}
function tavilySearchBody(params) {
  const body = {
    query: params.query,
    max_results: 5,
    search_depth: "basic",
    include_answer: true
  };
  if (params.allowedDomains.length > 0) {
    body.include_domains = params.allowedDomains;
  }
  if (params.blockedDomains.length > 0) {
    body.exclude_domains = params.blockedDomains;
  }
  return body;
}
function webSearchQuery(input, keys = ["query", "q", "search_query", "input"]) {
  if (typeof input === "string") {
    return input.trim();
  }
  if (typeof input !== "object" || input === null) {
    return "";
  }
  const record = input;
  for (const key of keys) {
    const value = record[key];
    if (typeof value === "string" && value.trim()) {
      return value.trim();
    }
  }
  return "";
}
function stringArray(value, options = {}) {
  const requireTrimmed = options.requireTrimmed ?? true;
  return Array.isArray(value) ? value.filter((item) => typeof item === "string" && (requireTrimmed ? item.trim().length > 0 : item.length > 0)) : [];
}
function trimSearchText(value, maxLength = 700) {
  return value.replaceAll(/\s+/g, " ").trim().slice(0, maxLength);
}

// packages/cli/src/lib/claude/content-format.ts
function stringifyAnthropicContent(content) {
  if (!content) {
    return "";
  }
  if (typeof content === "string") {
    return content;
  }
  return content.filter((block) => block.type === "text").map((block) => block.text).join(`
`);
}
function stringifyUnknown(value) {
  return typeof value === "string" ? value : JSON.stringify(value ?? "");
}
function formatToolResultContent(content, isError) {
  const prefix = isError ? `[tool_result error]
` : "";
  if (typeof content === "string") {
    return `${prefix}${content}`;
  }
  if (Array.isArray(content)) {
    const parts = content.map(formatContentBlockForToolResult).filter((part) => part.length > 0);
    return `${prefix}${parts.join(`
`)}`;
  }
  return `${prefix}${stringifyUnknown(content)}`;
}
function formatContentBlockForToolResult(block) {
  if (typeof block !== "object" || block === null) {
    return stringifyUnknown(block);
  }
  const record = block;
  if (record.type === "text" && typeof record.text === "string") {
    return record.text;
  }
  if (record.type === "image") {
    const source = typeof record.source === "object" && record.source !== null ? record.source : {};
    const mediaType = typeof source.media_type === "string" ? ` ${source.media_type}` : "";
    return `[image${mediaType} in tool result]`;
  }
  if (record.type === "url" && typeof record.url === "string") {
    return `[url in tool result] ${record.url}`;
  }
  if (record.type === "tool_reference" && typeof record.tool_name === "string") {
    return `Loaded deferred tool: ${record.tool_name}`;
  }
  return stringifyUnknown(block);
}
function formatWebSearchToolResult(block) {
  const errorCode = typeof block.error_code === "string" ? block.error_code : undefined;
  if (block.type === "web_search_tool_result_error") {
    return `Web search error${errorCode ? ` (${errorCode})` : ""}: ${formatToolResultContent(block.content)}`;
  }
  const content = block.content;
  if (Array.isArray(content)) {
    const lines = content.flatMap((item, index) => formatWebSearchResultItem(item, index));
    return lines.length > 0 ? lines.join(`

`) : "Web search returned no results.";
  }
  if (typeof content === "object" && content !== null) {
    const record = content;
    if (record.type === "web_search_tool_result_error") {
      const code = typeof record.error_code === "string" ? record.error_code : errorCode;
      return `Web search error${code ? ` (${code})` : ""}: ${formatToolResultContent(record.content)}`;
    }
  }
  return formatToolResultContent(content);
}
function formatWebSearchResultItem(item, index) {
  if (typeof item !== "object" || item === null) {
    return [`${index + 1}. ${stringifyUnknown(item)}`];
  }
  const record = item;
  if (record.type === "web_search_tool_result_error") {
    const code = typeof record.error_code === "string" ? record.error_code : undefined;
    return [
      `Web search error${code ? ` (${code})` : ""}: ${formatToolResultContent(record.content)}`
    ];
  }
  const title = stringField(record, "title") ?? stringField(record, "page_title") ?? "Untitled result";
  const url = stringField(record, "url") ?? stringField(record, "source");
  const snippet = stringField(record, "text") ?? stringField(record, "snippet") ?? stringField(record, "description");
  return [
    [
      `${index + 1}. ${title}`,
      ...url ? [`URL: ${url}`] : [],
      ...snippet ? [`Snippet: ${trimSearchText(snippet)}`] : []
    ].join(`
`)
  ];
}
function stringField(record, key) {
  const value = record[key];
  return typeof value === "string" && value.length > 0 ? value : undefined;
}
function objectKeys(value) {
  return typeof value === "object" && value !== null ? Object.keys(value) : undefined;
}
function parseJsonOrEmpty(value) {
  if (!value) {
    return {};
  }
  try {
    return JSON.parse(value);
  } catch {
    return {};
  }
}
function mapStopReason(reason, usage) {
  if (reason === "tool_calls") {
    return "tool_use";
  }
  if (reason === "length") {
    if (usage && isShortLengthStop(usage.outputTokens, usage.requestedMaxTokens)) {
      return "end_turn";
    }
    return "max_tokens";
  }
  return "end_turn";
}
function isShortLengthStop(outputTokens, requestedMaxTokens) {
  if (typeof outputTokens !== "number" || !Number.isFinite(outputTokens) || typeof requestedMaxTokens !== "number" || !Number.isFinite(requestedMaxTokens)) {
    return false;
  }
  const output = Math.max(0, Math.floor(outputTokens));
  const requested = Math.max(1, Math.floor(requestedMaxTokens));
  if (output >= requested) {
    return false;
  }
  const nearRequested = output >= Math.floor(requested * 0.9) || requested - output <= 1024;
  return !nearRequested;
}

// packages/cli/src/lib/claude/native-web-search-response.ts
import { randomUUID as randomUUID2 } from "node:crypto";
function createClaudeNativeWebSearchRecord({
  input,
  outcome,
  fallbackErrorCode = "unavailable"
}) {
  return {
    id: `srvtoolu_${randomUUID2().replaceAll("-", "")}`,
    name: "web_search",
    input,
    result: searchResultContent(outcome, fallbackErrorCode)
  };
}
function nativeWebSearchBlocks(record) {
  return [
    {
      type: "server_tool_use",
      id: record.id,
      name: record.name,
      input: record.input
    },
    {
      type: "web_search_tool_result",
      tool_use_id: record.id,
      content: record.result
    }
  ];
}
function searchResultContent(outcome, fallbackErrorCode) {
  if (!outcome) {
    return { type: "web_search_tool_result_error", error_code: fallbackErrorCode };
  }
  if (outcome.errorCode) {
    return { type: "web_search_tool_result_error", error_code: outcome.errorCode };
  }
  return outcome.results.flatMap((result) => {
    const url = result.url?.trim();
    if (!url) {
      return [];
    }
    return [
      {
        type: "web_search_result",
        title: result.title?.trim() || "Untitled",
        url
      }
    ];
  });
}

// packages/cli/src/lib/claude/translate-request.ts
init_dist();

// packages/cli/src/lib/system-messages.ts
function foldSystemMessages(messages) {
  const systemMessages = messages.filter((message) => message.role === "system");
  const first = systemMessages[0];
  if (!first || systemMessages.length === 1 && messages[0] === first) {
    return messages;
  }
  const text = systemMessages.map((message) => message.content).filter((content) => typeof content === "string" && content.trim() !== "");
  const rest = messages.filter((message) => message.role !== "system");
  return text.length > 0 ? [{ ...first, content: text.join(`

`) }, ...rest] : rest;
}

// packages/cli/src/lib/reasoning-history.ts
var REASONING_HISTORY_ENV = "NCONNECT_REASONING_HISTORY";
var REASONING_HISTORY_MODES = ["off", "interleaved", "full"];
var DEFAULT_REASONING_HISTORY_MODE = "full";
function isReasoningHistoryMode(value) {
  return REASONING_HISTORY_MODES.includes(value);
}
function resolveReasoningHistoryMode(env = process.env) {
  const raw = env[REASONING_HISTORY_ENV]?.trim();
  if (!raw) {
    return DEFAULT_REASONING_HISTORY_MODE;
  }
  const normalized = raw.toLowerCase();
  if (isReasoningHistoryMode(normalized)) {
    return normalized;
  }
  throw new Error(`${REASONING_HISTORY_ENV} must be one of: ${REASONING_HISTORY_MODES.join(", ")}. ` + `Received ${JSON.stringify(raw)}.`);
}
function reasoningHistoryPolicy(mode) {
  const effective = mode ?? DEFAULT_REASONING_HISTORY_MODE;
  return {
    includeHistoricalReasoning: effective !== "off",
    clearThinking: effective !== "full"
  };
}
function currentReasoningHistoryPolicy(env = process.env) {
  return reasoningHistoryPolicy(resolveReasoningHistoryMode(env));
}

// packages/cli/src/lib/claude/vision.ts
init_dist();
import { createHash as createHash3 } from "node:crypto";
function isImageBlock(block) {
  return typeof block === "object" && block !== null && block.type === "image";
}
function isUrlImageBlock(block) {
  return typeof block === "object" && block !== null && block.type === "url";
}
async function callVisionModel(model, imageUrl, options, signal) {
  const body = {
    model,
    messages: [
      {
        role: "user",
        content: [
          { type: "text", text: VISION_PROMPT },
          { type: "image_url", image_url: { url: imageUrl } }
        ]
      }
    ],
    reasoning: { enabled: false },
    temperature: 0.6,
    top_p: 0.95,
    max_tokens: 800,
    stream: false
  };
  try {
    const response = await fetch(`${NEBIUS_BASE_URL}/chat/completions`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${options.apiKey}`,
        "Content-Type": "application/json"
      },
      body: JSON.stringify(body),
      ...signal ? { signal } : {}
    });
    const text = await response.text();
    if (!response.ok) {
      debug(options, "vision error", { model, status: response.status, body: text.slice(0, 500) });
      return { ok: false, model, error: `vision model returned ${response.status}` };
    }
    let json;
    try {
      json = JSON.parse(text);
    } catch {
      return { ok: false, model, error: "vision model returned non-JSON" };
    }
    const message = json.choices?.[0]?.message;
    const description = (message?.content || message?.reasoning || "").trim();
    if (!description) {
      return { ok: false, model, error: "vision model returned empty content" };
    }
    const usage = json.usage ?? {};
    return {
      ok: true,
      model,
      description,
      usage: {
        promptTokens: usage.prompt_tokens ?? 0,
        completionTokens: usage.completion_tokens ?? 0,
        cachedTokens: usage.cached_tokens ?? 0
      }
    };
  } catch (err) {
    debug(options, "vision error", {
      model,
      error: err instanceof Error ? err.message : String(err)
    });
    return { ok: false, model, error: err instanceof Error ? err.message : String(err) };
  }
}
async function describeImage(block, options) {
  const imageUrl = toDataUrl(block);
  if (!imageUrl) {
    return { description: "[Image unavailable: could not read image data]", model: "none" };
  }
  const visionModels = getVisionModels();
  const raceDelayMs = visionFailoverRaceDelayMs();
  if (raceDelayMs !== undefined && visionModels.length >= 2) {
    const raced = await describeImageWithDelayedFailoverRace(imageUrl, options, raceDelayMs);
    if (raced !== undefined) {
      return raced;
    }
  }
  for (const model of visionModels) {
    const outcome = await callVisionModel(model.id, imageUrl, options);
    if (outcome.ok) {
      return { description: outcome.description, model: outcome.model, usage: outcome.usage };
    }
    debug(options, "vision fallback", { from: outcome.model, reason: outcome.error });
  }
  return {
    description: "[Image description unavailable: all vision models failed]",
    model: "none"
  };
}
async function describeImageWithDelayedFailoverRace(imageUrl, options, delayMs) {
  const visionModels = getVisionModels();
  const primary = visionModels[0];
  const fallback = visionModels[1];
  if (!primary || !fallback) {
    return;
  }
  const primaryController = new AbortController;
  let fallbackController;
  let fallbackStarted = false;
  let fallbackPromise;
  let fallbackTimer;
  const primaryPromise = callVisionModel(primary.id, imageUrl, options, primaryController.signal).then((outcome) => ({ source: "primary", outcome }));
  const startFallback = () => {
    fallbackStarted = true;
    fallbackController = new AbortController;
    fallbackPromise = callVisionModel(fallback.id, imageUrl, options, fallbackController.signal).then((outcome) => ({ source: "fallback", outcome }));
    return fallbackPromise;
  };
  const delayedFallbackPromise = new Promise((resolve) => {
    fallbackTimer = setTimeout(() => {
      startFallback().then(resolve);
    }, delayMs);
  });
  const first = await Promise.race([primaryPromise, delayedFallbackPromise]);
  if (first.outcome.ok) {
    if (fallbackTimer && !fallbackStarted) {
      clearTimeout(fallbackTimer);
    }
    if (first.source === "primary") {
      fallbackController?.abort();
    } else {
      primaryController.abort();
    }
    return {
      description: first.outcome.description,
      model: first.outcome.model,
      usage: first.outcome.usage
    };
  }
  debug(options, "vision fallback", { from: first.outcome.model, reason: first.outcome.error });
  if (fallbackTimer && !fallbackStarted) {
    clearTimeout(fallbackTimer);
    const second = await startFallback();
    if (second.outcome.ok) {
      return {
        description: second.outcome.description,
        model: second.outcome.model,
        usage: second.outcome.usage
      };
    }
    debug(options, "vision fallback", {
      from: second.outcome.model,
      reason: second.outcome.error
    });
    return;
  }
  const second = first.source === "primary" ? await fallbackPromise : await primaryPromise;
  if (second?.outcome.ok) {
    return {
      description: second.outcome.description,
      model: second.outcome.model,
      usage: second.outcome.usage
    };
  }
  if (second && !second.outcome.ok) {
    debug(options, "vision fallback", { from: second.outcome.model, reason: second.outcome.error });
  }
  return;
}
function visionFailoverRaceDelayMs() {
  const raw = process.env.NCONNECT_VISION_FAILOVER_RACE_DELAY_MS;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed >= 0 ? parsed : undefined;
}
function toDataUrl(block) {
  if (isImageBlock(block)) {
    const { source } = block;
    if (source.type === "base64" && source.data && source.media_type) {
      return `data:${source.media_type};base64,${source.data}`;
    }
    if (source.type === "url" && source.url) {
      return source.url;
    }
    return null;
  }
  return block.url;
}
function imageBlockKey(block) {
  if (isImageBlock(block)) {
    const { source } = block;
    if (source.type === "base64" && source.data) {
      return `base64:${source.media_type ?? ""}:${createHash3("sha256").update(source.data).digest("hex")}`;
    }
    if (source.type === "url" && source.url) {
      return `url:${source.url}`;
    }
    return `unknown:${JSON.stringify(source)}`;
  }
  return `url:${block.url}`;
}
function debug(options, label, value) {
  if (!options.debug) {
    return;
  }
  process.stderr.write(`[nconnect vision] ${label}: ${JSON.stringify(value)}
`);
}

// packages/cli/src/lib/claude/translate-request.ts
var NCONNECT_IDENTITY_PROMPT = "You are a Nebius Token Factory model routed through nconnect, not Anthropic Claude.";
function defaultReasoningEffort() {
  return normalizeNebiusReasoningEffort(process.env.NCONNECT_REASONING_EFFORT) ?? "none";
}
function nebiusReasoningEffort(body, targetModel, autoEffort) {
  if (!acceptsReasoningEffort(targetModel.id)) {
    return;
  }
  const explicitEffort = normalizeNebiusReasoningEffort(body.reasoning_effort ?? body.effort ?? body.thinking?.effort);
  if (explicitEffort) {
    return applyEffortBounds(explicitEffort, targetModel);
  }
  if (autoEffort) {
    return applyEffortBounds(autoEffort, targetModel);
  }
  return applyEffortBounds(defaultReasoningEffort(), targetModel);
}
function applyEffortBounds(effort, targetModel) {
  const bound = effort === "none" ? minimumReasoningEffort(targetModel.id) : effort === "max" ? maximumReasoningEffort(targetModel.id) : undefined;
  return bound ?? effort;
}
function normalizeNebiusReasoningEffort(value) {
  if (typeof value !== "string") {
    return;
  }
  const effort = value.toLowerCase();
  if (effort === "none" || effort === "minimal" || effort === "off") {
    return "none";
  }
  if (effort === "low") {
    return "low";
  }
  if (effort === "medium") {
    return "medium";
  }
  if (effort === "high") {
    return "high";
  }
  if (effort === "max" || effort === "xhigh") {
    return "max";
  }
  return;
}
function toOpenAITools(tools, options) {
  if (!tools || tools.length === 0) {
    return;
  }
  const hasNativeWebSearch = tools.some(isNativeWebSearchTool);
  return tools.flatMap((tool) => {
    if (hasNativeWebSearch && !isNativeWebSearchTool(tool) && tool.name === "web_search") {
      debugLog2(options, "dropped colliding custom web_search tool", {
        name: tool.name,
        type: tool.type
      });
      return [];
    }
    return [
      {
        type: "function",
        function: {
          name: openAIToolName(tool),
          description: tool.description ?? "",
          parameters: toOpenAIToolParameters(tool)
        }
      }
    ];
  });
}
function openAIToolName(tool) {
  return isNativeWebSearchTool(tool) ? "web_search" : tool.name ?? "tool";
}
function toOpenAIToolParameters(tool) {
  if (tool.input_schema) {
    return tool.input_schema;
  }
  if (isNativeWebSearchTool(tool)) {
    return {
      type: "object",
      properties: {
        query: {
          type: "string",
          description: "Search query."
        }
      },
      required: ["query"],
      additionalProperties: false
    };
  }
  return { type: "object", properties: {} };
}
function toOpenAIToolChoice(toolChoice) {
  if (!toolChoice || typeof toolChoice !== "object") {
    return;
  }
  const choice = toolChoice;
  if (choice.type === "auto") {
    return "auto";
  }
  if (choice.type === "any") {
    return "required";
  }
  if (choice.type === "tool" && typeof choice.name === "string" && choice.name) {
    return { type: "function", function: { name: choice.name } };
  }
  return;
}
function nativeServerTools(tools) {
  return (tools ?? []).flatMap((tool) => {
    if (!isNativeWebSearchTool(tool)) {
      return [];
    }
    return [{ kind: "web_search", name: "web_search", definition: tool }];
  });
}
function isNativeWebSearchTool(tool) {
  return tool.type?.startsWith("web_search") === true;
}
function claudeNativeToolMaxUses(tool) {
  return nativeToolMaxUses(tool);
}
function withClaudeNativeToolSystemPrompt(messages, nativeTools) {
  return withNativeToolSystemPrompt(messages, nativeTools, {
    mergeLeadingSystemMessages,
    toolName: (tool) => tool.name
  });
}
async function runClaudeWebSearch(input, tool, options) {
  return runWebSearchDetailed({
    query: input,
    queryKeys: ["query", "q"],
    allowedDomains: stringArray(tool.allowed_domains, { requireTrimmed: false }),
    blockedDomains: stringArray(tool.blocked_domains, { requireTrimmed: false }),
    tavilyApiKey: process.env.TAVILY_API_KEY,
    debugLog: (label, value) => debugLog2(options, label, value),
    missingApiKeyMessage: "Web search error: TAVILY_API_KEY is not set. Set it in the repo .env (TAVILY_API_KEY=...) and retry.",
    snippetLength: 600
  });
}
function imagePart(block) {
  if (!isImageBlock(block) && !isUrlImageBlock(block)) {
    return;
  }
  const url = toDataUrl(block);
  return url ? { type: "image_url", image_url: { url } } : { type: "text", text: "[Image unavailable: could not read image data]" };
}
var NO_REASONING_RECORDED = "[nconnect: no reasoning was recorded for this turn, for example because a different model produced it.]";
function toOpenAIMessages(body, targetModel, reasoningMode, nativeImages = false) {
  const historyPolicy = reasoningMode === undefined ? currentReasoningHistoryPolicy() : reasoningHistoryPolicy(reasoningMode);
  const reasoningRequired = targetModel ? requiresReasoningOnAssistantTurns(targetModel.id) : false;
  const systemParts = [
    targetModel ? `${NCONNECT_IDENTITY_PROMPT} Backend: ${targetModel.name} (${targetModel.id}).` : NCONNECT_IDENTITY_PROMPT
  ];
  const system = stringifyAnthropicContent(body.system);
  if (system) {
    systemParts.push(system);
  }
  const messages = [{ role: "system", content: systemParts.join(`

`) }];
  for (const message of body.messages ?? []) {
    if (typeof message.content === "string") {
      messages.push({ role: message.role, content: message.content });
      continue;
    }
    const textParts = [];
    const reasoningParts = [];
    const toolCalls = [];
    const parts = [];
    let hasImage = false;
    const sendImages = nativeImages && message.role === "user";
    for (const block of message.content) {
      if (block.type === "text") {
        textParts.push(block.text);
        parts.push({ type: "text", text: block.text });
      } else if (sendImages && (block.type === "image" || block.type === "url")) {
        const part = imagePart(block);
        if (part) {
          parts.push(part);
          hasImage = true;
        }
      } else if (block.type === "thinking") {
        reasoningParts.push(block.thinking);
      } else if (block.type === "redacted_thinking") {
        reasoningParts.push(block.data);
      } else if (block.type === "tool_result") {
        messages.push({
          role: "tool",
          tool_call_id: block.tool_use_id,
          content: formatToolResultContent(block.content, block.is_error)
        });
        if (sendImages && Array.isArray(block.content)) {
          for (const inner of block.content) {
            const part = imagePart(inner);
            if (part) {
              parts.push({ type: "text", text: `[Image from tool result ${block.tool_use_id}]` });
              parts.push(part);
              hasImage = true;
            }
          }
        }
      } else if (block.type === "web_search_tool_result" || block.type === "web_search_tool_result_error") {
        messages.push({
          role: "tool",
          tool_call_id: block.tool_use_id ?? "web_search",
          content: formatWebSearchToolResult(block)
        });
      } else if (block.type === "tool_use" || block.type === "server_tool_use") {
        toolCalls.push({
          id: block.id,
          type: "function",
          function: { name: block.name, arguments: JSON.stringify(block.input ?? {}) }
        });
      }
    }
    const content = textParts.join(`
`);
    if (hasImage || content || reasoningParts.length > 0 || toolCalls.length > 0) {
      messages.push({
        role: message.role,
        content: hasImage ? parts : content || null,
        ...reasoningParts.length > 0 && (historyPolicy.includeHistoricalReasoning || reasoningRequired) ? { reasoning_content: reasoningParts.join(`
`) } : reasoningRequired && message.role === "assistant" ? { reasoning_content: NO_REASONING_RECORDED } : {},
        ...toolCalls.length > 0 ? { tool_calls: toolCalls } : {}
      });
    }
  }
  return targetModel && requiresSingleSystemMessage(targetModel.id) ? foldSystemMessages(messages) : messages;
}
function mergeLeadingSystemMessages(messages) {
  const systemParts = [];
  let index = 0;
  while (index < messages.length && messages[index]?.role === "system") {
    const content = messages[index]?.content;
    if (typeof content === "string" && content.trim()) {
      systemParts.push(content);
    }
    index += 1;
  }
  if (systemParts.length === 0) {
    return messages.slice(index);
  }
  return [{ role: "system", content: systemParts.join(`

`) }, ...messages.slice(index)];
}
function debugLog2(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}

// packages/cli/src/lib/claude/translate-response.ts
function thinkingSignature(reasoning) {
  return `nconnect:${stableHash(reasoning)}`;
}
function resolveTargetModel(requestedModel, options) {
  if (isAutoModel(requestedModel)) {
    return autoModelSelection();
  }
  const supported = getClaudeSupportedModels().find((model) => model.alias === requestedModel || model.definition.id === requestedModel);
  return supported ?? { alias: options.modelId, definition: options.modelDefinition };
}
function findClaudeModel(modelId, options) {
  if (isAutoModel(modelId)) {
    return autoModelSelection();
  }
  const supported = getClaudeSupportedModels().find((model) => model.alias === modelId || model.definition.id === modelId);
  if (supported) {
    return supported;
  }
  if (modelId === options.modelId || modelId === options.targetModelId) {
    return { alias: options.modelId, definition: options.modelDefinition };
  }
  return;
}
function claudeModelResponse(model) {
  return {
    id: model.alias,
    type: "model",
    object: "model",
    display_name: `Nebius ${model.definition.name}`,
    max_input_tokens: safeClaudeInputLimit(model.definition),
    max_tokens: model.definition.limit.output,
    created_at: "2026-06-16T00:00:00Z"
  };
}
function countTokensResponse(body, options, rawBytes, estimator) {
  if (typeof rawBytes === "number" && rawBytes > 0) {
    const estimate = estimator?.estimate(rawBytes) ?? Math.ceil(rawBytes / APPROX_CHARS_PER_TOKEN);
    return { input_tokens: Math.max(1, estimate) };
  }
  const targetModel = options ? resolveTargetModel(body.model, options).definition : undefined;
  const estimatedBytes = jsonByteLength({
    messages: targetModel ? toOpenAIMessages({ ...body, max_tokens: 1 }, targetModel) : [
      {
        system: body.system,
        messages: body.messages
      }
    ],
    tools: body.tools,
    tool_choice: body.tool_choice
  });
  const estimatedTokens = Math.max(1, Math.ceil(estimatedBytes / APPROX_CHARS_PER_TOKEN));
  return {
    input_tokens: estimatedTokens
  };
}
function toAnthropicMessage(response, model) {
  const choice = response.choices?.[0];
  const message = choice?.message ?? {};
  const requestedMaxTokens = response._nconnectRequestedMaxTokens;
  const nativeWebSearches = response._nconnectNativeWebSearches ?? [];
  const content = [];
  const reasoning = message.reasoning ?? message.reasoning_content;
  if (reasoning) {
    content.push({
      type: "thinking",
      thinking: reasoning,
      signature: thinkingSignature(reasoning)
    });
  }
  for (const search of nativeWebSearches) {
    content.push(...nativeWebSearchBlocks(search));
  }
  if (message.content) {
    content.push({ type: "text", text: message.content });
  }
  for (const toolCall of message.tool_calls ?? []) {
    content.push({
      type: "tool_use",
      id: toolCall.id ?? `toolu_${randomUUID3().replaceAll("-", "")}`,
      name: toolCall.function?.name ?? "tool",
      input: parseJsonOrEmpty(toolCall.function?.arguments)
    });
  }
  return {
    id: response.id ?? `msg_${randomUUID3().replaceAll("-", "")}`,
    type: "message",
    role: "assistant",
    model,
    content,
    stop_reason: message.tool_calls?.length ? "tool_use" : mapStopReason(choice?.finish_reason, {
      outputTokens: response.usage?.completion_tokens,
      requestedMaxTokens
    }),
    stop_sequence: null,
    usage: {
      input_tokens: response.usage?.prompt_tokens ?? 0,
      output_tokens: response.usage?.completion_tokens ?? 0,
      ...nativeWebSearches.length > 0 ? { server_tool_use: { web_search_requests: nativeWebSearches.length } } : {}
    }
  };
}

// packages/cli/src/lib/claude/request-routing.ts
var BACKGROUND_MODEL_ENV = "NCONNECT_BACKGROUND_MODEL";
var CLASSIFIER_SYSTEM_MARKER = "monitor for autonomous AI coding agents";
var CLASSIFIER_VERDICT_MARKERS = ["<block>yes", "<block>no"];
var TITLE_SYSTEM_MARKERS = [
  "You are naming a coding session",
  "Generate a concise, sentence-case title"
];
function systemText(system) {
  if (typeof system === "string") {
    return system;
  }
  return (system ?? []).map((block) => block.type === "text" ? block.text : "").join(`
`);
}
function classifyClaudeRequest(body) {
  if (body.tools?.length) {
    return "standard";
  }
  const system = systemText(body.system);
  if (body.stream !== true && (system.includes(CLASSIFIER_SYSTEM_MARKER) || CLASSIFIER_VERDICT_MARKERS.every((marker) => system.includes(marker)))) {
    return "auto_mode_classifier";
  }
  if (TITLE_SYSTEM_MARKERS.some((marker) => system.includes(marker))) {
    return "session_title";
  }
  return "standard";
}
function backgroundModel(env = process.env) {
  const configured = env[BACKGROUND_MODEL_ENV]?.trim();
  if (configured && ["off", "false", "0", "none"].includes(configured.toLowerCase())) {
    return;
  }
  const definition = configured ? findModelById(configured) : getDefaultModel();
  return definition ? { alias: definition.anthropicAlias ?? definition.id, definition } : undefined;
}
function isUserModelChoice(body) {
  return classifyClaudeRequest(body) === "standard";
}
function resolveClaudeRequestRoute(body, options, env = process.env) {
  const requested = resolveTargetModel(body.model, options);
  const kind = classifyClaudeRequest(body);
  const isAuto = requested.definition.id === AUTO_MODEL_ID;
  if (kind !== "standard") {
    const background = backgroundModel(env);
    if (background) {
      return { targetModel: background, kind };
    }
    return {
      targetModel: isAuto ? selection(autoCandidates(options.autoSettings ?? {}).fast) : requested,
      kind
    };
  }
  if (!isAuto) {
    return { targetModel: requested, kind };
  }
  if (!isAutoModel(body.model)) {
    return {
      targetModel: selection(autoCandidates(options.autoSettings ?? {}).fast),
      kind,
      auto: AUTO_HARNESS_CALL
    };
  }
  const { auto, model } = resolveClaudeAuto(body, options.isCompactionRequest === true, options.autoDecider, options.autoSettings ?? {});
  return { targetModel: selection(model), kind, auto };
}
function servedModelName(body, options, served) {
  return isAutoModel(body.model) && served.definition.id !== AUTO_MODEL_ID ? served.alias : body.model ?? options.modelId;
}
function selection(definition) {
  return { alias: definition.anthropicAlias ?? definition.id, definition };
}

// packages/cli/src/lib/claude/native-images.ts
init_dist();
var CLAUDE_IMAGES_ENV = "NCONNECT_CLAUDE_IMAGES";
var NATIVE_IMAGE_LIMIT = 8;
function sendsImagesNatively(model, env = process.env) {
  if (env[CLAUDE_IMAGES_ENV]?.trim().toLowerCase() === "describe") {
    return false;
  }
  return isVisionModel(model);
}

// packages/cli/src/lib/model-preferences.ts
import path5 from "node:path";

// packages/cli/src/lib/paths.ts
import os3 from "node:os";
import path4 from "node:path";
function nconnectHome2() {
  return process.env.NCONNECT_HOME || path4.join(os3.homedir(), ".nconnect");
}

// packages/cli/src/lib/model-preferences.ts
init_nebius_core();
function preferencesPath() {
  return path5.join(nconnectHome2(), "preferences.json");
}
var lastRecorded = new Map;
async function recordAgentModel(agent, modelId) {
  if (!modelId || lastRecorded.get(agent) === modelId) {
    return;
  }
  lastRecorded.set(agent, modelId);
  try {
    const file = preferencesPath();
    const current = await readJsonIfExists(file) ?? {};
    if (current.models?.[agent] === modelId) {
      return;
    }
    await writeJsonAtomic(file, {
      ...current,
      models: { ...current.models ?? {}, [agent]: modelId }
    });
  } catch {}
}

// packages/cli/src/lib/proxy-perf.ts
import { performance } from "node:perf_hooks";
function createProxyPerfTracer(name, fields = {}, sink) {
  if (process.env.NCONNECT_PERF !== "1") {
    return disabledProxyPerfTracer;
  }
  const startedAt = performance.now();
  const spans = [];
  const marks = [];
  const seenMarks = new Set;
  let ended = false;
  const elapsed = () => performance.now() - startedAt;
  const recordSpan = (spanName, start, spanFields) => {
    spans.push({
      name: spanName,
      durationMs: roundMs(performance.now() - start),
      atMs: roundMs(elapsed()),
      ...spanFields ? { fields: spanFields } : {}
    });
  };
  return {
    enabled: true,
    async span(spanName, fn, spanFields) {
      const start = performance.now();
      try {
        return await fn();
      } finally {
        recordSpan(spanName, start, spanFields);
      }
    },
    spanSync(spanName, fn, spanFields) {
      const start = performance.now();
      try {
        return fn();
      } finally {
        recordSpan(spanName, start, spanFields);
      }
    },
    mark(markName, markFields) {
      marks.push({
        name: markName,
        atMs: roundMs(elapsed()),
        ...markFields ? { fields: markFields } : {}
      });
    },
    markOnce(markName, markFields) {
      if (seenMarks.has(markName)) {
        return;
      }
      seenMarks.add(markName);
      this.mark(markName, markFields);
    },
    end(endFields) {
      if (ended) {
        return;
      }
      ended = true;
      const payload = {
        name,
        totalMs: roundMs(elapsed()),
        fields,
        ...endFields ? { result: endFields } : {},
        spans,
        marks
      };
      try {
        sink?.(payload);
      } catch {}
      process.stderr.write(`[nconnect perf] ${JSON.stringify(payload)}
`);
    }
  };
}
var disabledProxyPerfTracer = {
  enabled: false,
  async span(_name, fn) {
    return await fn();
  },
  spanSync(_name, fn) {
    return fn();
  },
  mark() {},
  markOnce() {},
  end() {}
};
function roundMs(value) {
  return Math.round(value * 1000) / 1000;
}

// packages/cli/src/lib/http-util.ts
import { timingSafeEqual } from "node:crypto";
function requestPath(req) {
  return new URL(req.url ?? "/", "http://127.0.0.1").pathname;
}
async function readJsonBodyWithSize(req) {
  const chunks = [];
  for await (const chunk of req) {
    chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
  }
  const raw = Buffer.concat(chunks);
  const text = raw.toString("utf8");
  const body = text ? JSON.parse(text) : {};
  return { body, rawBytes: raw.length };
}
function writeJson(res, status, value) {
  if (res.headersSent) {
    if (!res.writableEnded) {
      res.end();
    }
    return;
  }
  res.writeHead(status, { "Content-Type": "application/json" });
  res.end(JSON.stringify(value));
}
function extractToken(req) {
  const authorization = req.headers.authorization;
  if (typeof authorization === "string" && authorization.startsWith("Bearer ")) {
    return authorization.slice("Bearer ".length);
  }
  const apiKey = req.headers["x-api-key"];
  return typeof apiKey === "string" ? apiKey : undefined;
}
function isAuthorized(req, authToken) {
  const token = extractToken(req);
  return token !== undefined && constantTimeEqual(token, authToken);
}
function constantTimeEqual(actual, expected) {
  if (typeof actual !== "string") {
    return false;
  }
  const actualBytes = Buffer.from(actual);
  const expectedBytes = Buffer.from(expected);
  if (actualBytes.length !== expectedBytes.length) {
    return false;
  }
  return timingSafeEqual(actualBytes, expectedBytes);
}

// packages/cli/src/lib/nebius-retry.ts
function parseRetryAfter(value) {
  if (!value) {
    return;
  }
  const seconds = Number.parseInt(value, 10);
  if (Number.isFinite(seconds) && seconds >= 0) {
    return seconds * 1000;
  }
  const dateMs = Date.parse(value);
  if (Number.isFinite(dateMs)) {
    return Math.max(0, dateMs - Date.now());
  }
  return;
}
function backoffMs(attempt) {
  const base = 1000 * 2 ** attempt;
  const jitter = (attempt % 2 === 0 ? 1 : -1) * base * 0.2;
  return Math.max(100, base + jitter);
}
function sleep(ms, signal) {
  return new Promise((resolve, reject) => {
    signal?.throwIfAborted();
    const onAbort = () => {
      clearTimeout(timer);
      reject(signal?.reason);
    };
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

// packages/cli/src/lib/nebius-client.ts
init_nebius_core();
import { randomUUID as randomUUID4 } from "node:crypto";

// packages/cli/src/lib/request-diagnostics.ts
import { appendFile as appendFile2, chmod, mkdir as mkdir2 } from "node:fs/promises";
import path6 from "node:path";
var REQUEST_DIAGNOSTICS_FILE = "request-diagnostics.jsonl";
async function persistRequestDiagnostic(diagnostic) {
  if (process.env.NCONNECT_REQUEST_DIAGNOSTICS === "0") {
    return;
  }
  const file = resolveRequestDiagnosticsPath();
  await mkdir2(path6.dirname(file), { recursive: true });
  await appendFile2(file, `${JSON.stringify({ at: new Date().toISOString(), ...diagnostic })}
`, {
    mode: 384
  });
  await chmod(file, 384).catch(() => {
    return;
  });
}
function resolveRequestDiagnosticsPath(home = nconnectHome2()) {
  return path6.join(home, REQUEST_DIAGNOSTICS_FILE);
}

// packages/cli/src/lib/nebius-client.ts
var RETRYABLE_STATUSES = new Set([429, 503]);
var MAX_RETRIES = 3;
var DEFAULT_STREAM_RETRIES = 1;
var DEFAULT_RESPONSE_HEADER_TIMEOUT_MS = 45000;
var DEFAULT_FALLBACK_MODEL = "moonshotai/Kimi-K3.1-Pro";
var DEFAULT_FALLBACK_COOLDOWN_MS = 60000;
var unhealthySince = new Map;
function fallbackModel() {
  const raw = process.env.NCONNECT_FALLBACK_MODEL;
  if (raw === undefined) {
    return DEFAULT_FALLBACK_MODEL;
  }
  const trimmed = raw.trim();
  const lower = trimmed.toLowerCase();
  if (trimmed === "" || lower === "off" || lower === "none" || lower === "0") {
    return;
  }
  return trimmed;
}
function fallbackCooldownMs() {
  const raw = Number.parseInt(process.env.NCONNECT_FALLBACK_COOLDOWN_MS ?? "", 10);
  return Number.isFinite(raw) && raw >= 0 ? raw : DEFAULT_FALLBACK_COOLDOWN_MS;
}
function markModelUnhealthy(model) {
  unhealthySince.set(model, Date.now());
}
function isModelUnhealthy(model) {
  const at = unhealthySince.get(model);
  return at !== undefined && Date.now() - at < fallbackCooldownMs();
}
function withModelReplaced(body, model) {
  try {
    const parsed = JSON.parse(body);
    parsed.model = model;
    return JSON.stringify(parsed);
  } catch {
    return body;
  }
}
function logFallback(reason, from, to) {
  persistRequestDiagnostic({
    phase: "fallback",
    reason,
    clientRequestId: randomUUID4(),
    model: to,
    error: reason === "circuit_open" ? `Model ${from} is in cooldown after a timeout; serving ${to} instead.` : `Model ${from} returned no response headers; failing over to ${to}.`
  }).catch(() => {
    return;
  });
}
function withModelFallback(fetcher, signal) {
  return async (body) => {
    const fallback = fallbackModel();
    const current = modelFromSerializedBody(body);
    if (fallback && current && current !== fallback && isModelUnhealthy(current)) {
      logFallback("circuit_open", current, fallback);
      return fetcher(withModelReplaced(body, fallback));
    }
    try {
      return await fetcher(body);
    } catch (err) {
      if (err instanceof NebiusResponseHeaderTimeoutError && !signal?.aborted && fallback && current && current !== fallback) {
        markModelUnhealthy(current);
        logFallback("header_timeout", current, fallback);
        return fetcher(withModelReplaced(body, fallback));
      }
      throw err;
    }
  };
}
var responseDiagnostics = new WeakMap;

class NebiusResponseHeaderTimeoutError extends Error {
  timeoutMs;
  requestId;
  constructor(timeoutMs, requestId) {
    super(`Nebius returned no response headers within ${timeoutMs}ms ` + `(client request ID: ${requestId}).`);
    this.timeoutMs = timeoutMs;
    this.requestId = requestId;
    this.name = "NebiusResponseHeaderTimeoutError";
  }
}
function getNebiusResponseDiagnostics(response) {
  return responseDiagnostics.get(response);
}
async function postChatCompletion(payload, options, signal, fit) {
  const doFetch = withModelFallback((body) => payload.stream === true ? streamFetchOnce(body, options, signal) : postChatCompletionOnce(body, options, signal), signal);
  if (!fit) {
    return doFetch(JSON.stringify(payload));
  }
  return fetchWithContextFit(payload, fit, doFetch);
}
async function postChatCompletionOnce(body, options, signal) {
  for (let attempt = 0;attempt <= MAX_RETRIES; attempt += 1) {
    let response;
    try {
      response = await fetchNebiusResponse(body, options, signal, attempt);
    } catch (err) {
      if (signal?.aborted) {
        throw err;
      }
      if (err instanceof NebiusResponseHeaderTimeoutError) {
        if (attempt < responseHeaderRetries()) {
          await sleep(backoffMs(attempt), signal);
          continue;
        }
        throw err;
      }
      if (attempt < MAX_RETRIES) {
        await sleep(backoffMs(attempt), signal);
        continue;
      }
      return syntheticOverloadedResponse(err instanceof Error ? err.message : String(err));
    }
    if (response.ok || !RETRYABLE_STATUSES.has(response.status) || attempt >= MAX_RETRIES) {
      return response;
    }
    await response.arrayBuffer().catch(() => {
      return;
    });
    await sleep(parseRetryAfter(response.headers.get("retry-after")) ?? backoffMs(attempt), signal);
  }
  return syntheticOverloadedResponse("Nebius request failed after retries.");
}
async function postChatCompletionStream(payload, options, signal, body, fit) {
  const doFetch = withModelFallback((b) => streamFetchOnce(b, options, signal), signal);
  if (body !== undefined || !fit) {
    return doFetch(body ?? JSON.stringify(payload));
  }
  return fetchWithContextFit(payload, fit, doFetch);
}
async function streamFetchOnce(body, options, signal) {
  const maxRetries = Math.max(streamRetries(), responseHeaderRetries());
  for (let attempt = 0;attempt <= maxRetries; attempt += 1) {
    let response;
    try {
      response = await fetchNebiusResponse(body, options, signal, attempt);
    } catch (err) {
      const allowedRetries = err instanceof NebiusResponseHeaderTimeoutError ? responseHeaderRetries() : streamRetries();
      if (signal?.aborted || attempt >= allowedRetries) {
        throw err;
      }
      await sleep(backoffMs(attempt), signal);
      continue;
    }
    if (response.ok || !RETRYABLE_STATUSES.has(response.status) || attempt >= maxRetries) {
      return response;
    }
    await response.arrayBuffer().catch(() => {
      return;
    });
    await sleep(parseRetryAfter(response.headers.get("retry-after")) ?? backoffMs(attempt), signal);
  }
  throw new Error("Nebius stream request failed after retries.");
}
async function fetchNebiusResponse(body, options, signal, attempt) {
  const clientRequestId = randomUUID4();
  const timeoutMs = responseHeaderTimeoutMs();
  const controller = new AbortController;
  let timeoutError;
  const abortFromCaller = () => controller.abort(signal?.reason);
  if (signal?.aborted) {
    abortFromCaller();
  } else {
    signal?.addEventListener("abort", abortFromCaller, { once: true });
  }
  const timeout = setTimeout(() => {
    timeoutError = new NebiusResponseHeaderTimeoutError(timeoutMs, clientRequestId);
    controller.abort(timeoutError);
  }, timeoutMs);
  timeout.unref?.();
  try {
    const response = await fetch(`${options.baseUrl ?? NEBIUS_BASE_URL2}/chat/completions`, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${options.apiKey}`,
        "Content-Type": "application/json",
        "X-Client-Request-ID": clientRequestId
      },
      body,
      signal: controller.signal
    });
    const responseRequestId = upstreamRequestId(response);
    responseDiagnostics.set(response, {
      clientRequestId,
      ...responseRequestId ? { upstreamRequestId: responseRequestId } : {}
    });
    return response;
  } catch (err) {
    signal?.removeEventListener("abort", abortFromCaller);
    const reason = timeoutError ? "timeout" : signal?.aborted ? "caller_abort" : "network_error";
    const surfaced = timeoutError ?? err;
    await persistRequestDiagnostic({
      phase: "response_headers",
      reason,
      clientRequestId,
      model: modelFromSerializedBody(body),
      attempt,
      ...timeoutError ? { timeoutMs } : {},
      error: surfaced instanceof Error ? surfaced.message : String(surfaced)
    }).catch(() => {
      return;
    });
    throw surfaced;
  } finally {
    clearTimeout(timeout);
  }
}
function responseHeaderTimeoutMs() {
  const raw = process.env.NCONNECT_RESPONSE_HEADER_TIMEOUT_MS;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed > 0 ? Math.max(100, parsed) : DEFAULT_RESPONSE_HEADER_TIMEOUT_MS;
}
function streamRetries() {
  const raw = process.env.NCONNECT_STREAM_RETRIES;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed >= 0 ? Math.floor(parsed) : DEFAULT_STREAM_RETRIES;
}
function responseHeaderRetries() {
  const raw = process.env.NCONNECT_RESPONSE_HEADER_RETRIES ?? process.env.NCONNECT_STREAM_RETRIES;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed >= 0 ? Math.floor(parsed) : DEFAULT_STREAM_RETRIES;
}
function upstreamRequestId(response) {
  return response.headers.get("x-request-id") ?? response.headers.get("request-id") ?? response.headers.get("cf-ray") ?? undefined;
}
function modelFromSerializedBody(body) {
  try {
    const parsed = JSON.parse(body);
    return typeof parsed.model === "string" ? parsed.model : undefined;
  } catch {
    return;
  }
}
async function fetchWithContextFit(payload, fit, doFetch) {
  let response = await doFetch(JSON.stringify(payload));
  const state = newContextFitState(payload);
  for (let attempt = 0;attempt < CONTEXT_FIT_MAX_ATTEMPTS; attempt += 1) {
    if (response.ok || response.status !== 400) {
      return response;
    }
    const text = await response.text();
    const outcome = applyContextFit(payload, text, fit.modelDefinition, state);
    if (!outcome.mutated) {
      return rebuildJsonResponse(text, response.status);
    }
    if (fit.debug) {
      process.stderr.write(`[nconnect proxy] context-fit retry (${outcome.action}): ` + `input ${outcome.inputTokens} tokens vs window ${outcome.contextWindow}
`);
    }
    if (outcome.action !== "max_tokens") {
      (fit.onContextTrim ?? emitContextTrimAlarm)({
        path: "retry",
        model: typeof payload.model === "string" ? payload.model : "",
        trimmedChars: outcome.freedChars,
        inputTokens: outcome.inputTokens,
        contextWindow: outcome.contextWindow,
        action: outcome.action,
        hard: outcome.hard
      });
    }
    response = await doFetch(JSON.stringify(payload));
  }
  if (!response.ok && response.status === 400) {
    return rebuildJsonResponse(await response.text(), response.status);
  }
  return response;
}
function rebuildJsonResponse(body, status) {
  return new Response(body, {
    status,
    headers: { "content-type": "application/json" }
  });
}
function syntheticOverloadedResponse(message) {
  return new Response(JSON.stringify({ error: { message } }), {
    status: 503,
    headers: { "content-type": "application/json" }
  });
}

// packages/cli/src/lib/claude/nebius-call.ts
var RETRYABLE_STATUSES2 = new Set([429, 503]);
var RETRYABLE_ERROR_CODES = new Set(["overloaded", "service_unavailable"]);
async function fetchNebius(payload, options, modelDefinition, signal) {
  const response = await postChatCompletion(payload, options, signal, {
    modelDefinition,
    debug: options.debug
  });
  if (response.ok) {
    return { ok: true, json: await response.json() };
  }
  const error = await mapNebiusError(response);
  debugLog3(options, "nebius error", {
    status: error.status,
    anthropicType: error.anthropicType,
    code: error.code,
    retryable: error.retryable,
    body: error.message.slice(0, 1000)
  });
  return { ok: false, error };
}
async function mapNebiusError(response) {
  const raw = await response.text();
  let code;
  let message = raw.slice(0, 500);
  try {
    const parsed = JSON.parse(raw);
    const err = parsed.error;
    if (err) {
      code = err.code ?? (typeof err.message === "object" ? err.message.code : undefined);
      const msg = typeof err.message === "object" ? err.message.message : typeof err.message === "string" ? err.message : undefined;
      message = msg ?? err.type ?? message;
    }
  } catch {}
  const retryAfterMs = parseRetryAfter(response.headers.get("retry-after"));
  const retryable = RETRYABLE_STATUSES2.has(response.status) || typeof code === "string" && RETRYABLE_ERROR_CODES.has(code);
  const mapped = mapStatusToAnthropicError(response.status);
  return {
    status: response.status,
    anthropicStatus: mapped.status,
    anthropicType: mapped.type,
    message: `Nebius API returned ${response.status}: ${message}`,
    code,
    retryAfterMs,
    retryable
  };
}
function mapStatusToAnthropicError(status) {
  switch (status) {
    case 400:
      return { status: 400, type: "invalid_request_error" };
    case 401:
      return { status: 401, type: "authentication_error" };
    case 402:
      return { status: 402, type: "billing_error" };
    case 403:
      return { status: 403, type: "permission_error" };
    case 404:
      return { status: 404, type: "not_found_error" };
    case 408:
      return { status: 408, type: "timeout_error" };
    case 429:
      return { status: 429, type: "rate_limit_error" };
    case 503:
      return { status: 503, type: "overloaded_error" };
    case 500:
    case 502:
    case 504:
      return { status: 500, type: "api_error" };
    default:
      return { status: status || 500, type: "api_error" };
  }
}
function writeAnthropicError(res, status, type, message) {
  writeJson(res, status, {
    type: "error",
    error: { type, message }
  });
}
function debugLog3(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}

// packages/cli/src/lib/claude/stream.ts
init_dist();
import { randomUUID as randomUUID5 } from "node:crypto";

// packages/cli/src/lib/native-web-search.ts
async function runNativeWebSearchCall({
  name,
  priorUses,
  maxUses,
  isWebSearch,
  recordUse,
  runSearch
}) {
  if (priorUses >= maxUses) {
    return `Web search error: max_uses_exceeded for ${name}. Do not call this tool again; answer from the results already provided or say search is unavailable.`;
  }
  if (!isWebSearch) {
    return "Unsupported native server tool.";
  }
  recordUse();
  return await runSearch();
}

// packages/cli/src/lib/sse.ts
function* takeSseEvents(buffer) {
  let current = buffer;
  let boundary = findSseBoundary(current);
  while (boundary) {
    const rawEvent = current.slice(0, boundary.index);
    current = current.slice(boundary.index + boundary.length);
    yield { payload: sseEventPayload(rawEvent), remaining: current };
    boundary = findSseBoundary(current);
  }
}
function findSseBoundary(buffer, fromIndex = 0) {
  let newline = buffer.indexOf(`
`, fromIndex);
  while (newline !== -1) {
    const next = newline + 1;
    const nextCode = buffer.charCodeAt(next);
    if (nextCode === 10) {
      return { index: newline, length: 2 };
    }
    if (nextCode === 13 && buffer.charCodeAt(next + 1) === 10) {
      return { index: newline, length: 3 };
    }
    if (newline > fromIndex && buffer.charCodeAt(newline - 1) === 13) {
      if (nextCode === 10) {
        return { index: newline - 1, length: 3 };
      }
      if (nextCode === 13 && buffer.charCodeAt(next + 1) === 10) {
        return { index: newline - 1, length: 4 };
      }
    }
    newline = buffer.indexOf(`
`, next);
  }
  return;
}
function sseDataPayload(rawEvent) {
  let payload = "";
  let hasData = false;
  let lineStart = 0;
  for (;; ) {
    let lineEnd = rawEvent.indexOf(`
`, lineStart);
    if (lineEnd === -1) {
      lineEnd = rawEvent.length;
    }
    const line = lineEnd > lineStart && rawEvent.charCodeAt(lineEnd - 1) === 13 ? rawEvent.slice(lineStart, lineEnd - 1) : rawEvent.slice(lineStart, lineEnd);
    if (line.startsWith("data:")) {
      const valueStart = line.charCodeAt(5) === 32 ? 6 : 5;
      if (hasData) {
        payload += `
`;
      }
      payload += line.slice(valueStart);
      hasData = true;
    }
    if (lineEnd === rawEvent.length) {
      break;
    }
    lineStart = lineEnd + 1;
  }
  return hasData ? payload : undefined;
}
function sseEventPayload(rawEvent) {
  return sseDataPayload(rawEvent) ?? "";
}
function createSseIdleWatchdog(idleTimeoutMs, createTimeoutError = () => new Error(`SSE stream produced no event for ${idleTimeoutMs}ms.`)) {
  let timer;
  let rejectIdle;
  let disposed = false;
  const arm = () => {
    if (disposed) {
      return;
    }
    if (timer) {
      timer.refresh();
      return;
    }
    timer = setTimeout(() => {
      const reject = rejectIdle;
      rejectIdle = undefined;
      timer = undefined;
      reject?.(createTimeoutError());
    }, idleTimeoutMs);
  };
  return {
    async read(reader) {
      const idle = new Promise((_, reject) => {
        rejectIdle = reject;
      });
      arm();
      try {
        return await Promise.race([reader.read(), idle]);
      } finally {
        rejectIdle = undefined;
      }
    },
    dispose() {
      disposed = true;
      rejectIdle = undefined;
      if (timer) {
        clearTimeout(timer);
        timer = undefined;
      }
    }
  };
}
function writeSse(res, event, data) {
  res.write(`event: ${event}
data: ${JSON.stringify(data)}

`);
}

// packages/cli/src/lib/nebius-stream.ts
var DEFAULT_STREAM_IDLE_TIMEOUT_MS = 120000;
var DEFAULT_STREAM_RETRIES2 = 1;

class NebiusSseIdleTimeoutError extends Error {
  timeoutMs;
  clientRequestId;
  upstreamRequestId;
  constructor(timeoutMs, clientRequestId, upstreamRequestId) {
    const ids = [
      clientRequestId ? `client request ID: ${clientRequestId}` : undefined,
      upstreamRequestId ? `upstream request ID: ${upstreamRequestId}` : undefined
    ].filter(Boolean);
    super(`Nebius stream produced no SSE event for ${timeoutMs}ms.` + (ids.length > 0 ? ` (${ids.join(", ")})` : ""));
    this.timeoutMs = timeoutMs;
    this.clientRequestId = clientRequestId;
    this.upstreamRequestId = upstreamRequestId;
    this.name = "NebiusSseIdleTimeoutError";
  }
}

class NebiusSsePrematureCloseError extends Error {
  clientRequestId;
  upstreamRequestId;
  constructor(clientRequestId, upstreamRequestId) {
    const ids = [
      clientRequestId ? `client request ID: ${clientRequestId}` : undefined,
      upstreamRequestId ? `upstream request ID: ${upstreamRequestId}` : undefined
    ].filter(Boolean);
    super("Nebius stream closed before the [DONE] event." + (ids.length > 0 ? ` (${ids.join(", ")})` : ""));
    this.clientRequestId = clientRequestId;
    this.upstreamRequestId = upstreamRequestId;
    this.name = "NebiusSsePrematureCloseError";
  }
}

class NebiusSseRetryResponseError extends Error {
  response;
  constructor(response) {
    super(`Nebius SSE retry returned HTTP ${response.status}.`);
    this.response = response;
    this.name = "NebiusSseRetryResponseError";
  }
}
async function* readNebiusSseWithRetry(initialResponse, retry, options) {
  const idleTimeoutMs = streamIdleTimeoutMs();
  const maxRetries = streamRetries2();
  let response = initialResponse;
  let attempt = 0;
  for (;; ) {
    try {
      for await (const data of readResponseSse(response, idleTimeoutMs)) {
        yield { data, attempt };
      }
      return;
    } catch (err) {
      if (!(err instanceof NebiusSseIdleTimeoutError) && !(err instanceof NebiusSsePrematureCloseError)) {
        throw err;
      }
      await persistStreamDiagnostic(response, err, attempt);
      if (options.isOutputStarted() || attempt >= maxRetries) {
        throw err;
      }
      options.onRetry?.({ attempt, maxRetries, timeoutMs: idleTimeoutMs });
      await sleep(backoffMs(attempt));
      const next = await retry();
      if (!next.ok) {
        throw new NebiusSseRetryResponseError(next);
      }
      if (!next.body) {
        throw new Error("Nebius returned no stream body after an SSE idle retry.");
      }
      response = next;
      attempt += 1;
    }
  }
}
async function* readResponseSse(response, idleTimeoutMs) {
  if (!response.body) {
    throw new Error("Nebius returned no stream body.");
  }
  const diagnostics = getNebiusResponseDiagnostics(response);
  const reader = response.body.getReader();
  const decoder = new TextDecoder;
  const watchdog = createSseIdleWatchdog(idleTimeoutMs, () => new NebiusSseIdleTimeoutError(idleTimeoutMs, diagnostics?.clientRequestId, diagnostics?.upstreamRequestId));
  let buffer = "";
  let sawDone = false;
  try {
    for (;; ) {
      const read = await watchdog.read(reader);
      if (read.done) {
        break;
      }
      buffer += decoder.decode(read.value, { stream: true });
      for (const event of takeSseEvents(buffer)) {
        buffer = event.remaining;
        if (event.payload) {
          if (event.payload === "[DONE]") {
            sawDone = true;
          }
          yield event.payload;
        }
      }
    }
  } catch (err) {
    if (err instanceof NebiusSseIdleTimeoutError) {
      await reader.cancel(err).catch(() => {
        return;
      });
    }
    throw err;
  } finally {
    watchdog.dispose();
    reader.releaseLock();
  }
  buffer += decoder.decode();
  const trailing = buffer.trim();
  if (trailing) {
    const payload = sseEventPayload(trailing);
    if (payload) {
      if (payload === "[DONE]") {
        sawDone = true;
      }
      yield payload;
    }
  }
  if (!sawDone) {
    throw new NebiusSsePrematureCloseError(diagnostics?.clientRequestId, diagnostics?.upstreamRequestId);
  }
}
async function persistStreamDiagnostic(response, error, attempt) {
  const diagnostics = getNebiusResponseDiagnostics(response);
  if (!diagnostics) {
    return;
  }
  await persistRequestDiagnostic({
    phase: "sse",
    reason: error instanceof NebiusSseIdleTimeoutError ? "idle_timeout" : "premature_close",
    clientRequestId: diagnostics.clientRequestId,
    upstreamRequestId: diagnostics.upstreamRequestId,
    attempt,
    ...error instanceof NebiusSseIdleTimeoutError ? { timeoutMs: error.timeoutMs } : {},
    error: error.message
  }).catch(() => {
    return;
  });
}
function streamIdleTimeoutMs() {
  const raw = process.env.NCONNECT_STREAM_IDLE_TIMEOUT_MS ?? process.env.NCONNECT_CODEX_STREAM_IDLE_TIMEOUT_MS;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed > 0 ? Math.max(100, parsed) : DEFAULT_STREAM_IDLE_TIMEOUT_MS;
}
function streamRetries2() {
  const raw = process.env.NCONNECT_STREAM_RETRIES ?? process.env.NCONNECT_CODEX_STREAM_IDLE_RETRIES;
  const parsed = raw ? Number.parseInt(raw, 10) : NaN;
  return Number.isFinite(parsed) && parsed >= 0 ? Math.floor(parsed) : DEFAULT_STREAM_RETRIES2;
}

// packages/cli/src/lib/claude/stream.ts
var CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS3 = 32000;
var CLAUDE_RESPONSE_OUTPUT_HEADROOM_TOKENS = 2048;
var CLAUDE_THINKING_OUTPUT_MAX_TOKENS = 8000;
async function streamAnthropicFromNebius(res, body, options, signal, perf) {
  const run = () => {
    const route = resolveClaudeRequestRoute(body, options);
    const targetModel = route.targetModel;
    const messages = toOpenAIMessages(body, targetModel.definition, undefined, sendsImagesNatively(targetModel.definition));
    const nativeTools = nativeServerTools(body.tools);
    const upstreamMessages = nativeTools.length > 0 ? withClaudeNativeToolSystemPrompt(messages, nativeTools) : messages;
    const tools = toOpenAITools(body.tools, options);
    const reasoningEffort = options.isCompactionRequest ? undefined : nebiusReasoningEffort(body, targetModel.definition, route.auto?.effort);
    const maxTokens = clampClaudeClientMaxTokens(body.max_tokens, targetModel.definition, options);
    return {
      targetModel,
      messages,
      nativeTools,
      upstreamMessages,
      tools,
      reasoningEffort,
      maxTokens
    };
  };
  const translated = perf ? perf.spanSync("translate_request", run) : run();
  const { targetModel, nativeTools, upstreamMessages, tools, reasoningEffort } = translated;
  const { maxTokens } = translated;
  const payload = {
    model: targetModel.definition.id,
    messages: upstreamMessages,
    max_tokens: maxTokens,
    stop: body.stop_sequences,
    temperature: body.temperature,
    tools,
    tool_choice: toOpenAIToolChoice(body.tool_choice),
    ...options.isCompactionRequest ? { reasoning: { enabled: false } } : reasoningEffort ? { reasoning_effort: reasoningEffort } : {},
    chat_template_kwargs: {
      clear_thinking: options.isCompactionRequest === true || currentReasoningHistoryPolicy().clearThinking,
      ...options.isCompactionRequest ? {} : noReasoningTemplateArgs(targetModel.definition.id, reasoningEffort)
    },
    stream: true,
    stream_options: { include_usage: true }
  };
  const estimatedInputTokens = estimateInputTokensFromRawBytes(options);
  applyEstimatedContextBudget(payload, targetModel.definition, options, "stream", estimatedInputTokens);
  debugLog4(options, "nebius stream request", {
    model: payload.model,
    messageCount: payload.messages.length,
    toolCount: payload.tools?.length ?? 0,
    maxTokens: payload.max_tokens,
    reasoningEffort
  });
  let response;
  try {
    response = await postNebiusStream(payload, options, signal, perf);
  } catch (err) {
    const message = err instanceof Error ? err.message : String(err);
    const timedOut = err instanceof NebiusResponseHeaderTimeoutError;
    writeAnthropicError(res, timedOut ? 504 : 503, timedOut ? "timeout_error" : "overloaded_error", message);
    return { ok: false, status: timedOut ? 504 : 503, error: message };
  }
  if (!response.ok) {
    const error = await mapNebiusError(response);
    debugLog4(options, "nebius stream error", {
      status: error.status,
      anthropicType: error.anthropicType,
      code: error.code,
      body: error.message.slice(0, 1000)
    });
    writeAnthropicError(res, error.anthropicStatus, error.anthropicType, error.message);
    return { ok: false, status: error.anthropicStatus, error: error.message };
  }
  if (!response.body) {
    const message = "Nebius returned no stream body.";
    writeAnthropicError(res, 500, "api_error", message);
    return { ok: false, status: 500, error: message };
  }
  res.writeHead(200, {
    "Content-Type": "text/event-stream",
    "Cache-Control": "no-cache",
    Connection: "keep-alive"
  });
  res.flushHeaders?.();
  res.socket?.setNoDelay(true);
  const messageId = `msg_${randomUUID5().replaceAll("-", "")}`;
  const model = servedModelName(body, options, targetModel);
  writeSse(res, "message_start", {
    type: "message_start",
    message: {
      id: messageId,
      type: "message",
      role: "assistant",
      model,
      content: [],
      stop_reason: null,
      stop_sequence: null,
      usage: { input_tokens: 0, output_tokens: 0 }
    }
  });
  if (nativeTools.length > 0) {
    try {
      return await streamAnthropicNativeToolLoop({
        res,
        initialResponse: response,
        initialPayload: payload,
        initialMessages: upstreamMessages.slice(),
        nativeTools,
        targetModel: targetModel.definition,
        model,
        options,
        ...signal ? { signal } : {}
      });
    } catch (err) {
      if (err instanceof NebiusSsePrematureCloseError) {
        return failAnthropicStream(res, 502, "api_error", err.message);
      }
      if (err instanceof NebiusSseIdleTimeoutError) {
        return failAnthropicStream(res, 504, "timeout_error", err.message);
      }
      if (err instanceof NebiusSseRetryResponseError) {
        const mapped = await mapNebiusError(err.response);
        return failAnthropicStream(res, mapped.anthropicStatus, mapped.anthropicType, mapped.message);
      }
      throw err;
    }
  }
  const blockManager = new StreamBlockManager(res, new StreamOutputBudget(options));
  let stopReason = "end_turn";
  let upstreamFinishReason = null;
  let inputTokens = 0;
  let outputTokens = 0;
  let cachedTokens = 0;
  let streamAttempt = 0;
  try {
    for await (const eventData of readNebiusSseWithRetry(response, () => postNebiusStream(payload, options, signal, perf, "upstream_fetch_retry"), {
      isOutputStarted: () => blockManager.hasActionableOutput(),
      onRetry: ({ attempt, maxRetries, timeoutMs }) => debugLog4(options, "retrying nebius stream after idle timeout", {
        attempt,
        maxRetries,
        model: payload.model,
        timeoutMs
      })
    })) {
      if (eventData.attempt !== streamAttempt) {
        streamAttempt = eventData.attempt;
        upstreamFinishReason = null;
        inputTokens = 0;
        outputTokens = 0;
        cachedTokens = 0;
      }
      const event = parseStreamData(eventData.data);
      if (!event) {
        continue;
      }
      const delta = event.delta;
      if (delta) {
        const reasoning = delta.reasoning ?? delta.reasoning_content;
        if (typeof reasoning === "string" && reasoning.length > 0) {
          if (options.isCompactionRequest) {
            perf?.markOnce("first_delta", { kind: "text" });
            blockManager.emitText(reasoning);
          } else {
            perf?.markOnce("first_delta", { kind: "thinking" });
            blockManager.emitThinking(reasoning);
          }
        }
        if (typeof delta.content === "string" && delta.content.length > 0) {
          perf?.markOnce("first_delta", { kind: "text" });
          blockManager.emitText(delta.content);
        }
        if (Array.isArray(delta.tool_calls)) {
          for (const toolCall of delta.tool_calls) {
            perf?.markOnce("first_delta", { kind: "tool_call" });
            blockManager.emitToolCall(toolCall);
          }
        }
      }
      if (event.usage) {
        inputTokens = event.usage.prompt_tokens ?? inputTokens;
        outputTokens = event.usage.completion_tokens ?? outputTokens;
        cachedTokens = event.usage.prompt_tokens_details?.cached_tokens ?? event.usage.cached_tokens ?? cachedTokens;
      }
      if (event.finish_reason) {
        upstreamFinishReason = event.finish_reason;
      }
    }
  } catch (err) {
    debugLog4(options, "nebius stream read error", {
      error: err instanceof Error ? err.message : String(err)
    });
    if (err instanceof NebiusSsePrematureCloseError) {
      return failAnthropicStream(res, 502, "api_error", err.message);
    }
    if (err instanceof NebiusSseIdleTimeoutError) {
      return failAnthropicStream(res, 504, "timeout_error", err.message);
    }
    if (err instanceof NebiusSseRetryResponseError) {
      const mapped = await mapNebiusError(err.response);
      return failAnthropicStream(res, mapped.anthropicStatus, mapped.anthropicType, mapped.message);
    }
  }
  stopReason = mapStopReason(upstreamFinishReason, {
    outputTokens,
    requestedMaxTokens: payload.max_tokens
  });
  if (options.isCompactionRequest && upstreamFinishReason === "length") {
    stopReason = "end_turn";
  }
  if (upstreamFinishReason === "length" && stopReason !== "max_tokens") {
    debugLog4(options, "downgraded short Nebius length stop", {
      outputTokens,
      requestedMaxTokens: payload.max_tokens
    });
  }
  blockManager.close();
  if (inputTokens > 0 || outputTokens > 0) {
    options.costTracker?.addUsage(inputTokens, cachedTokens, outputTokens, targetModel.definition);
  }
  debugLog4(options, "nebius stream done", {
    stopReason,
    usage: { inputTokens, outputTokens, cachedTokens },
    blocks: blockManager.summary(),
    outputBudget: blockManager.outputSummary()
  });
  writeSse(res, "message_delta", {
    type: "message_delta",
    delta: { stop_reason: stopReason, stop_sequence: null },
    usage: { input_tokens: inputTokens, output_tokens: outputTokens }
  });
  writeSse(res, "message_stop", { type: "message_stop" });
  res.end();
  return { ok: true, status: res.statusCode };
}
async function streamAnthropicNativeToolLoop({
  res,
  initialResponse,
  initialPayload,
  initialMessages,
  nativeTools,
  targetModel,
  model,
  options,
  signal
}) {
  const blockManager = new StreamBlockManager(res, new StreamOutputBudget(options));
  const nativeToolNames = new Set(nativeTools.map((tool) => tool.name));
  const nativeToolUses = new Map;
  const messages = initialMessages.slice();
  let response = initialResponse;
  let currentPayload = initialPayload;
  let stopReason = "end_turn";
  let inputTokens = 0;
  let outputTokens = 0;
  let cachedTokens = 0;
  let nativeWebSearchCount = 0;
  for (let turn = 0;turn < 5; turn += 1) {
    const collected = await collectNebiusStreamTurn(response, options, initialPayload.max_tokens, () => postNebiusStream(currentPayload, options, signal), () => blockManager.hasActionableOutput());
    inputTokens += collected.inputTokens;
    outputTokens += collected.outputTokens;
    cachedTokens += collected.cachedTokens;
    stopReason = collected.stopReason;
    const nativeToolCalls = collected.toolCalls.filter((toolCall) => nativeToolNames.has(toolCall.function.name ?? ""));
    if (nativeToolCalls.length === 0) {
      emitCollectedStreamTurn(blockManager, collected);
      break;
    }
    debugLog4(options, "stream native tool calls", {
      turn,
      toolCalls: nativeToolCalls.map((toolCall) => ({
        id: toolCall.id,
        name: toolCall.function.name,
        argumentsPreview: toolCall.function.arguments.slice(0, 300)
      }))
    });
    messages.push({
      role: "assistant",
      content: collected.text || null,
      ...collected.reasoning ? { reasoning_content: collected.reasoning } : {},
      tool_calls: collected.toolCalls.map((toolCall) => ({
        id: toolCall.id ?? `call_${randomUUID5().replaceAll("-", "")}`,
        type: "function",
        function: {
          name: toolCall.function.name ?? "tool",
          arguments: toolCall.function.arguments || "{}"
        }
      }))
    });
    const toolResults = await Promise.all(nativeToolCalls.map(async (toolCall) => {
      const id = toolCall.id ?? `call_${randomUUID5().replaceAll("-", "")}`;
      const name = toolCall.function.name ?? "web_search";
      const nativeTool = nativeTools.find((tool) => tool.name === name);
      const input = parseJsonOrEmpty(toolCall.function.arguments);
      const priorUses = nativeToolUses.get(name) ?? 0;
      const maxUses = nativeTool ? claudeNativeToolMaxUses(nativeTool.definition) : 0;
      let searchOutcome;
      const result = await runNativeWebSearchCall({
        name,
        priorUses,
        maxUses,
        isWebSearch: nativeTool?.kind === "web_search",
        recordUse: () => nativeToolUses.set(name, priorUses + 1),
        runSearch: async () => {
          searchOutcome = await runClaudeWebSearch(input, nativeTool.definition, options);
          return searchOutcome.text;
        }
      });
      return {
        id,
        result,
        search: createClaudeNativeWebSearchRecord({
          input,
          outcome: searchOutcome,
          fallbackErrorCode: priorUses >= maxUses ? "max_uses_exceeded" : "unavailable"
        })
      };
    }));
    for (const { id, result, search } of toolResults) {
      messages.push({ role: "tool", tool_call_id: id, content: result });
      blockManager.emitNativeWebSearch(search);
      nativeWebSearchCount += 1;
    }
    const nextPayload = {
      ...initialPayload,
      messages,
      model: targetModel.id,
      stream: true,
      stream_options: { include_usage: true }
    };
    debugLog4(options, "nebius stream native continuation request", {
      model: nextPayload.model,
      messageCount: messages.length,
      toolCount: Array.isArray(nextPayload.tools) ? nextPayload.tools.length : 0,
      turn: turn + 1
    });
    let nextResponse;
    try {
      nextResponse = await postNebiusStream(nextPayload, options, signal);
    } catch (err) {
      emitCollectedStreamTurn(blockManager, {
        reasoning: "",
        text: `Native server tool continuation failed: ${err instanceof Error ? err.message : String(err)}`,
        toolCalls: [],
        stopReason: "end_turn",
        inputTokens: 0,
        outputTokens: 0,
        cachedTokens: 0
      });
      stopReason = "end_turn";
      break;
    }
    if (!nextResponse.ok || !nextResponse.body) {
      const error = !nextResponse.ok ? await mapNebiusError(nextResponse) : undefined;
      emitCollectedStreamTurn(blockManager, {
        reasoning: "",
        text: error?.message ?? "Nebius returned no stream body after native server tool execution.",
        toolCalls: [],
        stopReason: "end_turn",
        inputTokens: 0,
        outputTokens: 0,
        cachedTokens: 0
      });
      stopReason = "end_turn";
      break;
    }
    response = nextResponse;
    currentPayload = nextPayload;
  }
  blockManager.close();
  if (inputTokens > 0 || outputTokens > 0) {
    options.costTracker?.addUsage(inputTokens, cachedTokens, outputTokens, targetModel);
  }
  debugLog4(options, "nebius native stream done", {
    model,
    stopReason,
    usage: { inputTokens, outputTokens, cachedTokens },
    blocks: blockManager.summary(),
    outputBudget: blockManager.outputSummary()
  });
  writeSse(res, "message_delta", {
    type: "message_delta",
    delta: { stop_reason: stopReason, stop_sequence: null },
    usage: {
      input_tokens: inputTokens,
      output_tokens: outputTokens,
      ...nativeWebSearchCount > 0 ? { server_tool_use: { web_search_requests: nativeWebSearchCount } } : {}
    }
  });
  writeSse(res, "message_stop", { type: "message_stop" });
  res.end();
  return { ok: true, status: res.statusCode };
}
async function postNebiusStream(payload, options, signal, perf, spanName = "upstream_fetch", spanFields) {
  const request = () => postChatCompletionStream(payload, options, signal, undefined, {
    modelDefinition: options.modelDefinition,
    debug: options.debug
  });
  return await (perf?.span(spanName, request, spanFields) ?? request());
}
async function collectNebiusStreamTurn(response, options, requestedMaxTokens, retry = async () => response, isOutputStarted = () => false) {
  const toolCalls = new Map;
  let upstreamFinishReason = null;
  const turn = {
    reasoning: "",
    text: "",
    toolCalls: [],
    stopReason: "end_turn",
    inputTokens: 0,
    outputTokens: 0,
    cachedTokens: 0
  };
  if (!response.body) {
    return turn;
  }
  let streamAttempt = 0;
  try {
    for await (const eventData of readNebiusSseWithRetry(response, retry, {
      isOutputStarted,
      onRetry: ({ attempt, maxRetries, timeoutMs }) => debugLog4(options, "retrying nebius native stream after idle timeout", {
        attempt,
        maxRetries,
        timeoutMs
      })
    })) {
      if (eventData.attempt !== streamAttempt) {
        streamAttempt = eventData.attempt;
        toolCalls.clear();
        upstreamFinishReason = null;
        turn.reasoning = "";
        turn.text = "";
        turn.inputTokens = 0;
        turn.outputTokens = 0;
        turn.cachedTokens = 0;
      }
      const event = parseStreamData(eventData.data);
      if (!event) {
        continue;
      }
      const delta = event.delta;
      if (delta) {
        const reasoning = delta.reasoning ?? delta.reasoning_content;
        if (typeof reasoning === "string") {
          turn.reasoning += reasoning;
        }
        if (typeof delta.content === "string") {
          turn.text += delta.content;
        }
        if (Array.isArray(delta.tool_calls)) {
          for (const chunk of delta.tool_calls) {
            const index = typeof chunk.index === "number" ? chunk.index : 0;
            const existing = toolCalls.get(index) ?? { index, function: { arguments: "" } };
            if (chunk.id) {
              existing.id = chunk.id;
            }
            if (chunk.function?.name) {
              existing.function.name = chunk.function.name;
            }
            if (chunk.function?.arguments) {
              existing.function.arguments += chunk.function.arguments;
            }
            toolCalls.set(index, existing);
          }
        }
      }
      if (event.usage) {
        turn.inputTokens = event.usage.prompt_tokens ?? turn.inputTokens;
        turn.outputTokens = event.usage.completion_tokens ?? turn.outputTokens;
        turn.cachedTokens = event.usage.prompt_tokens_details?.cached_tokens ?? event.usage.cached_tokens ?? turn.cachedTokens;
      }
      if (event.finish_reason) {
        upstreamFinishReason = event.finish_reason;
      }
    }
  } catch (err) {
    debugLog4(options, "nebius native stream read error", {
      error: err instanceof Error ? err.message : String(err)
    });
    throw err;
  }
  turn.stopReason = mapStopReason(upstreamFinishReason, {
    outputTokens: turn.outputTokens,
    requestedMaxTokens
  });
  if (upstreamFinishReason === "length" && turn.stopReason !== "max_tokens") {
    debugLog4(options, "downgraded short Nebius native length stop", {
      outputTokens: turn.outputTokens,
      requestedMaxTokens
    });
  }
  turn.toolCalls = [...toolCalls.values()].sort((a, b) => a.index - b.index);
  return turn;
}
function emitCollectedStreamTurn(blockManager, turn) {
  if (turn.reasoning) {
    blockManager.emitThinking(turn.reasoning);
  }
  if (turn.text) {
    blockManager.emitText(turn.text);
  }
  for (const toolCall of turn.toolCalls) {
    const fn = {
      arguments: toolCall.function.arguments
    };
    if (toolCall.function.name) {
      fn.name = toolCall.function.name;
    }
    const emittedToolCall = {
      index: toolCall.index,
      function: fn
    };
    if (toolCall.id) {
      emittedToolCall.id = toolCall.id;
    }
    blockManager.emitToolCall(emittedToolCall);
  }
}
function parseStreamData(data) {
  let parsed;
  try {
    parsed = JSON.parse(data);
  } catch {
    return null;
  }
  if (!parsed || typeof parsed !== "object") {
    return null;
  }
  const obj = parsed;
  const choices = obj.choices;
  const choice = Array.isArray(choices) && choices.length > 0 ? choices[0] : null;
  return {
    delta: choice?.delta ?? null,
    usage: obj.usage ?? null,
    finish_reason: typeof choice?.finish_reason === "string" ? choice.finish_reason : null
  };
}

class StreamBlockManager {
  res;
  outputBudget;
  nextIndex = 0;
  openBlock = null;
  blockCount = 0;
  actionableOutputStarted = false;
  constructor(res, outputBudget) {
    this.res = res;
    this.outputBudget = outputBudget;
  }
  emitThinking(reasoning) {
    const emittedReasoning = this.outputBudget.takeThinking(reasoning);
    if (!emittedReasoning) {
      return;
    }
    if (!this.openBlock || this.openBlock.type !== "thinking") {
      this.closeOpenBlock();
      this.openBlock = { type: "thinking", index: this.nextIndex, reasoning: "" };
      writeSse(this.res, "content_block_start", {
        type: "content_block_start",
        index: this.openBlock.index,
        content_block: { type: "thinking", thinking: "", signature: "" }
      });
      this.blockCount += 1;
    }
    this.openBlock.reasoning += emittedReasoning;
    writeSse(this.res, "content_block_delta", {
      type: "content_block_delta",
      index: this.openBlock.index,
      delta: { type: "thinking_delta", thinking: emittedReasoning }
    });
  }
  emitText(text) {
    const emittedText = this.outputBudget.takeText(text);
    if (!emittedText) {
      return;
    }
    this.actionableOutputStarted = true;
    if (!this.openBlock || this.openBlock.type !== "text") {
      this.closeOpenBlock();
      this.openBlock = { type: "text", index: this.nextIndex };
      writeSse(this.res, "content_block_start", {
        type: "content_block_start",
        index: this.openBlock.index,
        content_block: { type: "text", text: "" }
      });
      this.blockCount += 1;
    }
    writeSse(this.res, "content_block_delta", {
      type: "content_block_delta",
      index: this.openBlock.index,
      delta: { type: "text_delta", text: emittedText }
    });
  }
  emitToolCall(toolCall) {
    const tcIndex = typeof toolCall.index === "number" ? toolCall.index : 0;
    const name = toolCall.function?.name;
    const argsFragment = this.outputBudget.takeToolJson(toolCall.function?.arguments ?? "");
    this.actionableOutputStarted = true;
    const open = this.openBlock;
    if (open && open.type === "tool_use" && this.currentToolCallIndex === tcIndex) {
      if (argsFragment) {
        open.arguments += argsFragment;
        writeSse(this.res, "content_block_delta", {
          type: "content_block_delta",
          index: open.index,
          delta: { type: "input_json_delta", partial_json: argsFragment }
        });
      }
      return;
    }
    this.closeOpenBlock();
    const id = toolCall.id ?? `toolu_${randomUUID5().replaceAll("-", "")}`;
    const toolName = name ?? "tool";
    const block = {
      type: "tool_use",
      index: this.nextIndex,
      id,
      name: toolName,
      arguments: ""
    };
    this.openBlock = block;
    this.currentToolCallIndex = tcIndex;
    writeSse(this.res, "content_block_start", {
      type: "content_block_start",
      index: block.index,
      content_block: { type: "tool_use", id, name: toolName, input: {} }
    });
    this.blockCount += 1;
    if (argsFragment) {
      block.arguments += argsFragment;
      writeSse(this.res, "content_block_delta", {
        type: "content_block_delta",
        index: block.index,
        delta: { type: "input_json_delta", partial_json: argsFragment }
      });
    }
  }
  emitNativeWebSearch(search) {
    this.actionableOutputStarted = true;
    this.closeOpenBlock();
    const toolIndex = this.nextIndex;
    writeSse(this.res, "content_block_start", {
      type: "content_block_start",
      index: toolIndex,
      content_block: {
        type: "server_tool_use",
        id: search.id,
        name: search.name,
        input: {}
      }
    });
    writeSse(this.res, "content_block_delta", {
      type: "content_block_delta",
      index: toolIndex,
      delta: { type: "input_json_delta", partial_json: JSON.stringify(search.input ?? {}) }
    });
    writeSse(this.res, "content_block_stop", {
      type: "content_block_stop",
      index: toolIndex
    });
    this.nextIndex += 1;
    this.blockCount += 1;
    const resultIndex = this.nextIndex;
    writeSse(this.res, "content_block_start", {
      type: "content_block_start",
      index: resultIndex,
      content_block: {
        type: "web_search_tool_result",
        tool_use_id: search.id,
        content: search.result
      }
    });
    writeSse(this.res, "content_block_stop", {
      type: "content_block_stop",
      index: resultIndex
    });
    this.nextIndex += 1;
    this.blockCount += 1;
  }
  currentToolCallIndex = -1;
  closeOpenBlock() {
    if (!this.openBlock) {
      return;
    }
    if (this.openBlock.type === "thinking") {
      writeSse(this.res, "content_block_delta", {
        type: "content_block_delta",
        index: this.openBlock.index,
        delta: { type: "signature_delta", signature: thinkingSignature(this.openBlock.reasoning) }
      });
    }
    writeSse(this.res, "content_block_stop", {
      type: "content_block_stop",
      index: this.openBlock.index
    });
    this.nextIndex += 1;
    this.openBlock = null;
  }
  close() {
    this.closeOpenBlock();
  }
  hasOutput() {
    return this.blockCount > 0;
  }
  hasActionableOutput() {
    return this.actionableOutputStarted;
  }
  summary() {
    return `${this.blockCount} block(s)`;
  }
  outputSummary() {
    return this.outputBudget.summary();
  }
}
function failAnthropicStream(res, status, type, message) {
  writeSse(res, "error", { type: "error", error: { type, message } });
  res.end();
  return { ok: false, status, error: message };
}

class StreamOutputBudget {
  maxContentChars;
  maxThinkingChars;
  contentChars = 0;
  thinkingChars = 0;
  droppedThinkingChars = 0;
  droppedContentChars = 0;
  constructor(options) {
    const claudeMaxTokens = finitePositiveInteger(options.claudeCodeMaxOutputTokens) ?? CLAUDE_CODE_DEFAULT_MAX_OUTPUT_TOKENS3;
    const safeContentTokens = Math.max(1, claudeMaxTokens - CLAUDE_RESPONSE_OUTPUT_HEADROOM_TOKENS);
    this.maxContentChars = safeContentTokens * APPROX_CHARS_PER_TOKEN;
    this.maxThinkingChars = Math.min(safeContentTokens, CLAUDE_THINKING_OUTPUT_MAX_TOKENS) * APPROX_CHARS_PER_TOKEN;
  }
  takeThinking(value) {
    return this.take(value, true);
  }
  takeText(value) {
    return this.take(value, false);
  }
  takeToolJson(value) {
    return this.take(value, false);
  }
  summary() {
    return {
      contentChars: this.contentChars,
      thinkingChars: this.thinkingChars,
      droppedContentChars: this.droppedContentChars,
      droppedThinkingChars: this.droppedThinkingChars,
      maxContentChars: this.maxContentChars,
      maxThinkingChars: this.maxThinkingChars
    };
  }
  take(value, thinking) {
    if (!value) {
      return "";
    }
    const remainingContentChars = this.maxContentChars - this.contentChars;
    const remainingThinkingChars = thinking ? this.maxThinkingChars - this.thinkingChars : Infinity;
    const remaining = Math.max(0, Math.min(remainingContentChars, remainingThinkingChars));
    if (remaining <= 0) {
      this.drop(value.length, thinking);
      return "";
    }
    if (value.length <= remaining) {
      this.contentChars += value.length;
      if (thinking) {
        this.thinkingChars += value.length;
      }
      return value;
    }
    const emitted = value.slice(0, remaining);
    this.contentChars += emitted.length;
    if (thinking) {
      this.thinkingChars += emitted.length;
    }
    this.drop(value.length - emitted.length, thinking);
    return emitted;
  }
  drop(chars, thinking) {
    if (thinking) {
      this.droppedThinkingChars += chars;
    } else {
      this.droppedContentChars += chars;
    }
  }
}
function finitePositiveInteger(value) {
  if (typeof value !== "number" || !Number.isFinite(value)) {
    return;
  }
  return Math.max(1, Math.floor(value));
}
function debugLog4(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}
function estimateInputTokensFromRawBytes(options) {
  const rawBytes = options.rawBytes;
  if (typeof rawBytes !== "number" || rawBytes <= 0) {
    return 1;
  }
  if (options.costTracker) {
    return options.costTracker.tokenEstimator.estimate(rawBytes);
  }
  return Math.max(1, Math.ceil(rawBytes / APPROX_CHARS_PER_TOKEN));
}

// packages/cli/src/lib/claude/vision-resolver.ts
class LruCache {
  map = new Map;
  maxEntries;
  maxBytes;
  sizeOf;
  bytes = 0;
  constructor(maxEntries, maxBytes, sizeOf) {
    this.maxEntries = maxEntries;
    this.maxBytes = maxBytes;
    this.sizeOf = sizeOf ?? ((value) => typeof value === "string" ? value.length : 1);
  }
  get(key) {
    if (!this.map.has(key)) {
      return;
    }
    const value = this.map.get(key);
    this.map.delete(key);
    this.map.set(key, value);
    return value;
  }
  set(key, value) {
    const existing = this.map.get(key);
    if (existing !== undefined) {
      this.bytes -= this.sizeOf(existing);
      this.map.delete(key);
    }
    this.map.set(key, value);
    this.bytes += this.sizeOf(value);
    this.evict(key);
  }
  get size() {
    return this.map.size;
  }
  evict(justSet) {
    while (this.map.size > this.maxEntries || this.bytes > this.maxBytes) {
      const oldest = this.map.keys().next();
      if (oldest.done) {
        break;
      }
      const key = oldest.value;
      if (key === justSet) {
        break;
      }
      const value = this.map.get(key);
      this.bytes -= this.sizeOf(value);
      this.map.delete(key);
    }
    if (this.bytes < 0) {
      this.bytes = 0;
    }
  }
}
var IMAGE_CACHE_MAX_ENTRIES = 64;
var IMAGE_CACHE_MAX_BYTES = 4 * 1024 * 1024;
var imageDescriptionCache = new LruCache(IMAGE_CACHE_MAX_ENTRIES, IMAGE_CACHE_MAX_BYTES);
function messageImageBlocks(body) {
  const found = [];
  const visit = (block) => {
    if (isImageBlock(block) || isUrlImageBlock(block)) {
      found.push(block);
    }
  };
  for (const message of body.messages ?? []) {
    if (!Array.isArray(message.content)) {
      continue;
    }
    for (const block of message.content) {
      visit(block);
      if (block.type === "tool_result" && Array.isArray(block.content)) {
        block.content.forEach(visit);
      }
    }
  }
  return found;
}
async function resolveImageBlocks(body, options, keepNative = 0) {
  const descriptions = new Map;
  const kept = new Set(keepNative > 0 ? messageImageBlocks(body).slice(-keepNative) : []);
  const resolve = async (block) => {
    if (!isImageBlock(block) && !isUrlImageBlock(block)) {
      return block;
    }
    if (kept.has(block)) {
      return block;
    }
    const key = imageBlockKey(block);
    let cached = descriptions.get(key) ?? imageDescriptionCache.get(key);
    if (cached === undefined) {
      debugLog5(options, "vision describe start", { key });
      const result = await describeImage(block, {
        apiKey: options.apiKey,
        debug: options.debug
      });
      debugLog5(options, "vision describe done", {
        key,
        model: result.model,
        length: result.description.length,
        preview: result.description.slice(0, 200)
      });
      if (result.usage) {
        options.costTracker?.addVisionUsage(result.model, result.usage.promptTokens, result.usage.completionTokens);
      }
      cached = `${result.description}
[described by ${result.model}]`;
      imageDescriptionCache.set(key, cached);
    }
    descriptions.set(key, cached);
    return { type: "text", text: `[Image description]
${cached}` };
  };
  if (Array.isArray(body.system)) {
    body.system = await Promise.all(body.system.map((block) => resolve(block)));
  }
  for (const message of body.messages ?? []) {
    if (Array.isArray(message.content)) {
      message.content = await Promise.all(message.content.map(async (block) => {
        const resolved = await resolve(block);
        if (resolved.type === "tool_result" && Array.isArray(resolved.content)) {
          resolved.content = await Promise.all(resolved.content.map(async (innerBlock) => {
            return typeof innerBlock === "object" && innerBlock !== null ? await resolve(innerBlock) : innerBlock;
          }));
        }
        return resolved;
      }));
    }
  }
}
function extractImageBlocks(body) {
  const found = [];
  const knownTypes = new Set([
    "text",
    "thinking",
    "redacted_thinking",
    "tool_use",
    "server_tool_use",
    "tool_result",
    "tool_reference",
    "web_search_tool_result",
    "web_search_tool_result_error"
  ]);
  const inspectBlock = (block, location) => {
    if (typeof block !== "object" || block === null) {
      return;
    }
    const record = block;
    const type = record.type;
    const isImageLike = type === "image" || type === "url" || type === "document" || typeof type === "string" && !knownTypes.has(type);
    if (!isImageLike) {
      return;
    }
    const summary = { location, type, rawKeys: Object.keys(record) };
    const source = record.source;
    if (source) {
      summary.sourceType = source.type;
      summary.mediaType = source.media_type;
      const data = source.data;
      summary.dataPreview = typeof data === "string" ? `${data.slice(0, 32)}… (${data.length} chars)` : typeof data;
    }
    const url = record.url;
    if (typeof url === "string") {
      summary.urlPreview = url.length > 64 ? `${url.slice(0, 64)}…` : url;
    }
    found.push(summary);
  };
  const inspectContent = (content, location) => {
    if (!Array.isArray(content)) {
      return;
    }
    for (const block of content) {
      inspectBlock(block, location);
      const inner = block?.content;
      if (Array.isArray(inner)) {
        for (const innerBlock of inner) {
          inspectBlock(innerBlock, `${location}/tool_result`);
        }
      }
    }
  };
  inspectContent(body.system, "system");
  for (const message of body.messages ?? []) {
    inspectContent(message.content, `messages[${message.role}]`);
  }
  return found;
}
function debugLog5(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}

// packages/cli/src/lib/claude/chat-completions.ts
init_dist();
import { randomUUID as randomUUID6 } from "node:crypto";
async function callNebiusChatCompletions(body, options, signal, perf) {
  const translated = perf?.spanSync("translate_request", () => {
    const route = resolveClaudeRequestRoute(body, options);
    const targetModel = route.targetModel;
    const nativeTools = nativeServerTools(body.tools);
    const messages = toOpenAIMessages(body, targetModel.definition, undefined, sendsImagesNatively(targetModel.definition));
    const tools = toOpenAITools(body.tools, options);
    return { targetModel, nativeTools, messages, tools, autoEffort: route.auto?.effort };
  }) ?? (() => {
    const route = resolveClaudeRequestRoute(body, options);
    const targetModel = route.targetModel;
    const nativeTools = nativeServerTools(body.tools);
    const messages = toOpenAIMessages(body, targetModel.definition, undefined, sendsImagesNatively(targetModel.definition));
    const tools = toOpenAITools(body.tools, options);
    return { targetModel, nativeTools, messages, tools, autoEffort: route.auto?.effort };
  })();
  const { targetModel, nativeTools, messages, tools, autoEffort } = translated;
  const nativeToolNames = new Set(nativeTools.map((tool) => tool.name));
  const nativeToolUses = new Map;
  const nativeWebSearches = [];
  for (let turn = 0;turn < 5; turn += 1) {
    const reasoningEffort = options.isCompactionRequest ? undefined : nebiusReasoningEffort(body, targetModel.definition, autoEffort);
    const maxTokens = clampClaudeClientMaxTokens(body.max_tokens, targetModel.definition, options);
    const payload = {
      model: targetModel.definition.id,
      messages: turn === 0 && nativeTools.length > 0 ? withClaudeNativeToolSystemPrompt(messages, nativeTools) : messages,
      max_tokens: maxTokens,
      stop: body.stop_sequences,
      temperature: body.temperature,
      tools,
      tool_choice: toOpenAIToolChoice(body.tool_choice),
      ...options.isCompactionRequest ? { reasoning: { enabled: false } } : reasoningEffort ? { reasoning_effort: reasoningEffort } : {},
      chat_template_kwargs: {
        clear_thinking: options.isCompactionRequest === true || currentReasoningHistoryPolicy().clearThinking,
        ...options.isCompactionRequest ? {} : noReasoningTemplateArgs(targetModel.definition.id, reasoningEffort)
      },
      stream: false
    };
    const estimatedInputTokens = estimateInputTokensFromRawBytes2(options);
    applyEstimatedContextBudget(payload, targetModel.definition, options, "request", estimatedInputTokens);
    debugLog6(options, "nebius request", {
      model: payload.model,
      messageCount: payload.messages.length,
      toolCount: payload.tools?.length ?? 0,
      maxTokens: payload.max_tokens,
      reasoningEffort,
      nativeToolCount: nativeTools.length,
      turn
    });
    const response = await (perf?.span("upstream_fetch", () => fetchNebius(payload, options, targetModel.definition, signal), { turn }) ?? fetchNebius(payload, options, targetModel.definition, signal));
    if (!response.ok) {
      throw response.error;
    }
    const json = response.json;
    if (typeof payload.max_tokens === "number") {
      json._nconnectRequestedMaxTokens = payload.max_tokens;
    }
    const usage = json.usage;
    const promptTokens = usage?.prompt_tokens ?? 0;
    const completionTokens = usage?.completion_tokens ?? 0;
    const cachedTokens = usage?.prompt_tokens_details?.cached_tokens ?? usage?.cached_tokens ?? 0;
    const incrementalCost = options.costTracker?.addUsage(promptTokens, cachedTokens, completionTokens, targetModel.definition) ?? 0;
    debugLog6(options, "nebius response", {
      id: json.id,
      choices: json.choices?.length ?? 0,
      finishReason: json.choices?.[0]?.finish_reason,
      usage: { promptTokens, completionTokens, cachedTokens },
      incrementalCostUsd: Number(incrementalCost.toFixed(6)),
      toolCalls: json.choices?.[0]?.message?.tool_calls?.map((toolCall) => ({
        name: toolCall.function?.name,
        argumentsPreview: toolCall.function?.arguments?.slice(0, 300)
      }))
    });
    const toolCalls = json.choices?.[0]?.message?.tool_calls ?? [];
    const nativeToolCalls = toolCalls.filter((toolCall) => nativeToolNames.has(toolCall.function?.name ?? ""));
    if (nativeToolCalls.length === 0) {
      if (nativeWebSearches.length > 0) {
        json._nconnectNativeWebSearches = nativeWebSearches;
      }
      return json;
    }
    const reasoning = json.choices?.[0]?.message?.reasoning ?? json.choices?.[0]?.message?.reasoning_content;
    messages.push({
      role: "assistant",
      content: json.choices?.[0]?.message?.content ?? null,
      ...reasoning ? { reasoning_content: reasoning } : {},
      tool_calls: toolCalls.map((toolCall) => ({
        id: toolCall.id ?? `call_${randomUUID6().replaceAll("-", "")}`,
        type: "function",
        function: {
          name: toolCall.function?.name ?? "tool",
          arguments: toolCall.function?.arguments ?? "{}"
        }
      }))
    });
    for (const toolCall of nativeToolCalls) {
      const id = toolCall.id ?? `call_${randomUUID6().replaceAll("-", "")}`;
      const name = toolCall.function?.name ?? "web_search";
      const nativeTool = nativeTools.find((tool) => tool.name === name);
      const input = parseJsonOrEmpty(toolCall.function?.arguments);
      const priorUses = nativeToolUses.get(name) ?? 0;
      const maxUses = nativeTool ? claudeNativeToolMaxUses(nativeTool.definition) : 0;
      let searchOutcome;
      const result = await runNativeWebSearchCall({
        name,
        priorUses,
        maxUses,
        isWebSearch: nativeTool?.kind === "web_search",
        recordUse: () => nativeToolUses.set(name, priorUses + 1),
        runSearch: async () => {
          searchOutcome = await (perf?.span("native_tool", () => runClaudeWebSearch(input, nativeTool.definition, options), { name }) ?? runClaudeWebSearch(input, nativeTool.definition, options));
          return searchOutcome.text;
        }
      });
      nativeWebSearches.push(createClaudeNativeWebSearchRecord({
        input,
        outcome: searchOutcome,
        fallbackErrorCode: priorUses >= maxUses ? "max_uses_exceeded" : "unavailable"
      }));
      messages.push({ role: "tool", tool_call_id: id, content: result });
    }
  }
  const exhaustedResponse = {
    id: `msg_${randomUUID6().replaceAll("-", "")}`,
    choices: [
      {
        finish_reason: "stop",
        message: {
          content: "I could not complete the native web search because the model kept requesting additional search tool calls."
        }
      }
    ]
  };
  if (nativeWebSearches.length > 0) {
    exhaustedResponse._nconnectNativeWebSearches = nativeWebSearches;
  }
  return exhaustedResponse;
}
function debugLog6(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}
function estimateInputTokensFromRawBytes2(options) {
  const rawBytes = options.rawBytes;
  if (typeof rawBytes !== "number" || rawBytes <= 0) {
    return 1;
  }
  if (options.costTracker) {
    return options.costTracker.tokenEstimator.estimate(rawBytes);
  }
  return Math.max(1, Math.ceil(rawBytes / APPROX_CHARS_PER_TOKEN));
}

// packages/cli/src/lib/claude/proxy.ts
async function handleProxyRequest(req, res, options) {
  const path = requestPath(req);
  const perf = createProxyPerfTracer("claude.proxy", {
    method: req.method,
    path
  }, options.perfSink);
  debugLog7(options, "http request", { method: req.method, url: req.url, path });
  if (req.method === "HEAD" && path === "/") {
    res.writeHead(200);
    res.end();
    return;
  }
  if (req.method === "GET" && path === "/healthz") {
    writeJson(res, 200, { ok: true });
    return;
  }
  if (!isAuthorized(req, options.authToken)) {
    writeAnthropicError(res, 401, "authentication_error", "Unauthorized local proxy request.");
    return;
  }
  if (req.method === "GET" && path === "/v1/models") {
    writeJson(res, 200, {
      data: [autoModelSelection(), ...getClaudeSupportedModels()].map(claudeModelResponse)
    });
    return;
  }
  if (req.method === "GET" && path.startsWith("/v1/models/")) {
    const modelId = decodeURIComponent(path.slice("/v1/models/".length));
    const model = findClaudeModel(modelId, options);
    if (!model) {
      writeAnthropicError(res, 404, "not_found_error", `Unknown model "${modelId}".`);
      return;
    }
    writeJson(res, 200, claudeModelResponse(model));
    return;
  }
  if (req.method === "POST" && path === "/v1/messages/count_tokens") {
    const { body: parsedBody, rawBytes } = await readJsonBodyWithSize(req);
    const body = parsedBody;
    if (!body || typeof body !== "object") {
      writeAnthropicError(res, 400, "invalid_request_error", "Request body must be an object.");
      return;
    }
    if (!body.model) {
      writeAnthropicError(res, 400, "invalid_request_error", "model is required.");
      return;
    }
    if (!Array.isArray(body.messages)) {
      writeAnthropicError(res, 400, "invalid_request_error", "messages must be an array.");
      return;
    }
    writeJson(res, 200, countTokensResponse(body, options, rawBytes, options.costTracker?.tokenEstimator));
    return;
  }
  if (req.method !== "POST" || path !== "/v1/messages") {
    writeAnthropicError(res, 404, "not_found_error", `Unsupported route ${req.method ?? ""} ${req.url ?? ""}`.trim());
    return;
  }
  const { body: parsedBody, rawBytes } = await perf.span("body_read_parse", () => readJsonBodyWithSize(req));
  const body = parsedBody;
  const upstreamAbort = new AbortController;
  const markClientDisconnected = () => {
    upstreamAbort.abort();
  };
  req.once("aborted", markClientDisconnected);
  res.once("close", () => {
    if (!res.writableEnded) {
      markClientDisconnected();
    }
  });
  options.costTracker?.noteRequestBytes(rawBytes);
  options.costTracker?.beginRequest();
  debugLog7(options, "anthropic request", () => ({
    model: body.model,
    stream: body.stream,
    messageCount: body.messages?.length ?? 0,
    toolCount: body.tools?.length ?? 0,
    tools: summarizeAnthropicTools(body.tools)
  }));
  if (isAutoModel(body.model) && isUserModelChoice(body)) {
    recordAgentModel(options.agent ?? "claude", AUTO_MODEL_ID);
  } else if (body.model && isUserModelChoice(body)) {
    const requested = getClaudeSupportedModels().find((m) => m.alias === body.model || m.definition.id === body.model);
    if (requested && requested.definition.id !== CLAUDE_HAIKU_MODEL.id) {
      recordAgentModel(options.agent ?? "claude", requested.definition.id);
    }
  }
  const compactionTuning = tuneClaudeCompactionRequest(body, {
    claudeCodeMaxOutputTokens: options.claudeCodeMaxOutputTokens,
    userConfiguredClaudeMaxOutputTokens: options.claudeCodeMaxOutputTokensUserSet
  });
  if (compactionTuning.detected) {
    debugLog7(options, "claude compaction request tuned", compactionTuning);
  }
  if (options.autoDecider && isAutoModel(body.model) && isUserModelChoice(body) && !compactionTuning.detected) {
    await perf.span("auto_decider", () => primeAutoDecider(options.autoDecider, claudeAutoSignals(body).prompt, {
      nebiusApiKey: options.apiKey,
      nebiusBaseUrl: options.baseUrl,
      debug: options.debug
    }));
  }
  const route = resolveClaudeRequestRoute(body, {
    ...options,
    isCompactionRequest: compactionTuning.detected
  });
  if (route.auto) {
    debugLog7(options, "auto route", {
      tier: route.auto.tier,
      reason: route.auto.reason,
      model: route.targetModel.definition.id
    });
  }
  const imageBlocks = extractImageBlocks(body);
  if (imageBlocks.length > 0) {
    debugLog7(options, "image blocks detected", imageBlocks);
  }
  if (imageBlocks.length > 0) {
    const keepNative = sendsImagesNatively(route.targetModel.definition) ? NATIVE_IMAGE_LIMIT : 0;
    await perf.span("vision_image_resolution", () => resolveImageBlocks(body, options, keepNative), { imageBlockCount: imageBlocks.length, keepNative });
  } else {
    perf.mark("vision_image_resolution_skipped", { imageBlockCount: 0 });
  }
  const budgetRawBytes = imageBlocks.length > 0 ? undefined : rawBytes;
  if (imageBlocks.length > 0) {
    debugLog7(options, "ignored raw byte estimator after image resolution", {
      rawBytes,
      imageBlockCount: imageBlocks.length
    });
  }
  if (body.stream) {
    await perf.span("stream_response", () => streamAnthropicFromNebius(res, body, {
      ...options,
      rawBytes: budgetRawBytes,
      isCompactionRequest: compactionTuning.detected
    }, upstreamAbort.signal, perf), { nativeToolCount: nativeServerTools(body.tools).length });
    const delta = options.costTracker?.requestDelta;
    const totals = options.costTracker?.totals;
    if (options.debug && delta && totals) {
      debugLog7(options, "request cost", {
        requestCostUsd: Number(delta.costUsd.toFixed(6)),
        requestInputTokens: delta.promptTokens,
        requestCachedTokens: delta.cachedTokens,
        requestOutputTokens: delta.completionTokens,
        sessionTotalCostUsd: Number(totals.costUsd.toFixed(6))
      });
    }
    perf.end({ status: res.statusCode, stream: true });
    return;
  }
  const openAiResponse = await callNebiusChatCompletions(body, {
    ...options,
    rawBytes: budgetRawBytes,
    isCompactionRequest: compactionTuning.detected
  }, upstreamAbort.signal, perf);
  if (compactionTuning.detected && openAiResponse.choices?.[0]?.finish_reason === "length") {
    openAiResponse.choices[0].finish_reason = "stop";
  }
  if (compactionTuning.detected) {
    const message = openAiResponse.choices?.[0]?.message;
    if (message && !message.content) {
      const reasoning = message.reasoning_content ?? message.reasoning;
      if (reasoning) {
        message.content = reasoning;
        message.reasoning = null;
        message.reasoning_content = null;
      }
    }
  }
  const anthropicMessage = perf.spanSync("response_map", () => toAnthropicMessage(openAiResponse, servedModelName(body, options, route.targetModel)));
  const delta = options.costTracker?.requestDelta;
  const totals = options.costTracker?.totals;
  if (options.debug && delta && totals) {
    debugLog7(options, "request cost", {
      requestCostUsd: Number(delta.costUsd.toFixed(6)),
      requestInputTokens: delta.promptTokens,
      requestCachedTokens: delta.cachedTokens,
      requestOutputTokens: delta.completionTokens,
      sessionTotalCostUsd: Number(totals.costUsd.toFixed(6))
    });
  }
  writeJson(res, 200, anthropicMessage);
  perf.end({ status: res.statusCode, stream: false });
}
function debugLog7(options, label, value) {
  writeProxyDebugLog("nconnect proxy", options, label, value);
}
function summarizeAnthropicTools(tools) {
  if (!tools || tools.length === 0) {
    return;
  }
  return tools.map((tool) => ({
    name: tool.name,
    type: tool.type,
    maxUses: tool.max_uses,
    inputSchemaKeys: objectKeys(tool.input_schema),
    rawKeys: Object.keys(tool)
  }));
}
export {
  handleProxyRequest,
  resolveClaudeModel
};
