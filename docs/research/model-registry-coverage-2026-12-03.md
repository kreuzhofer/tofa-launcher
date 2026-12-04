# Model coverage review, 2026-12-03

On the frozen 25-ID project inventory, the reviewed registry admits 21 main models in each Codex launcher (previously 6) and 24 in each Claude launcher (previously 21). Every new admission is Experimental. This review used an active exact provider flavor with a display name, explicit text and tool support, and a documented context size. Codex additionally requires Responses and a context above 4096 tokens. Claude uses Chat Completions through its relay. The counts apply on compatible macOS ARM64 with the default Guardian on adapted Codex routes. [Parity fixture](../../internal/tofa/testdata/model-audit-2026-12-03.tsv) · [Coverage changes](../../internal/tofa/testdata/model-coverage-2026-12-03.tsv)

## Main-role decisions

Each Codex cell applies to Codex CLI (adapted and direct) and Codex Desktop (adapted). Each Claude cell applies to Claude Code CLI and experimental Claude Desktop (relay). Existing platform gates and project authorization still apply.

| Exact ID | Codex main | Claude main |
| --- | --- | --- |
| `MiniMaxAI/MiniMax-M3` | Unavailable → Experimental | Experimental |
| `MiniMaxAI/MiniMax-M3.1-Flash` | Unavailable → Experimental | Experimental |
| `NousResearch/Hermes-4-405B` | Unavailable → Experimental | Experimental |
| `Qwen/Qwen3-30B-A3B-Instruct-2507` | Unavailable → Experimental | Experimental |
| `Qwen/Qwen3.8-27B` | Unavailable → Experimental | Experimental |
| `deepseek-ai/DeepSeek-V4-Pro-0813` | Unavailable → Experimental | Experimental |
| `deepseek-ai/DeepSeek-V4.1-Flash-1017-fast` | Unavailable → Experimental | Unavailable → Experimental |
| `google/gemma-3-27b-it` | Unavailable | Unavailable → Experimental |
| `meta-models/muse-spark-open` | Unavailable → Experimental | Experimental |
| `nvidia/NVIDIA-Nemotron-3-Nano-30B-A3B` | Unavailable → Experimental | Experimental |
| `nvidia/Nemotron-3.5-Super-VL` | Unavailable → Experimental | Experimental |
| `nvidia/Nemotron-3_5-Lightning` | Unavailable → Experimental | Experimental |
| `nvidia/nemotron-3-super-120b-a12b` | Unavailable → Experimental | Experimental |
| `reflection/beam` | Unavailable → Experimental | Experimental |
| `thinkingmachines/Inkling-2-Small` | Unavailable → Experimental | Experimental |
| `zai-org/GLM-5.4` | Unavailable → Experimental | Unavailable → Experimental |

The 15 new Codex mains have flavor-level `responses_api`, `function_calling` and `text` declarations. The three newly eligible Claude mains use their exact provider IDs as relay aliases with reviewed text input, text output and tools. Existing alias and translation overrides continue to apply to their original models. No Supported records were added. [Registry](../../internal/tofa/assets/model-registry.json) · [Verification records](../../internal/tofa/assets/model-verification.json)

## Other roles and reviewed limits

- Adapted Codex CLI and Desktop keep the seven previously reviewed Guardian IDs, six of which appear in the audited project. New main-model admissions carry no Guardian eligibility. Direct Codex CLI retains the client's native reviewer. Claude binds the launched model to the relay.
- Codex Desktop retains its independent automatic naming role for `nvidia/Nemotron-3_5-Lightning`. Its new Experimental main role uses ordinary chat admission. Naming and main disables apply independently.
- The audit captured an error status on the GLM-5.4 parent. Its earlier public response had SHA-256 `44213254cb952be1de0cb6ebd084d0ce09d8e9d97c268ff63e31de2afd6c7e50`. The reviewed response marks the parent active and its flavor non-deprecated. The flavor supplies text, tools, Responses and a 1,048,576-token limit. Both main roles are eligible.
- MiniMax-M3 and Gemma list visual use cases alongside a text-to-text model type. The reviewed descriptors expose text input only. Codex exposes text and image, where reviewed, for multimodal models. The feed also advertises video for some models. Video is outside these Codex descriptors.
- Gemma, GPT-OSS-120B and GLM-5.2 omit an explicit Responses declaration. Codex holds them Unavailable. Qwen3-Embedding-8B has an embedding model type and lacks reviewed chat capabilities for either client.
- Some older flavors omit the optional deprecation flag. Their parent records are active. Missing Responses and tool declarations remain unresolved. Existing Codex mains keep their reviewed context limits and dated evaluation evidence. No new reasoning controls, output limits, billing claims or live model-quality findings were established.
- The current feed omits `deepseek-ai/DeepSeek-V4.1-Flash` and `Qwen/Qwen3-235B-A22B-Instruct-2507`. Keep their reviewed records for projects that still authorize the exact ID. A new flavor requires its own review. Matching operational disables take precedence.

## Reproduce the preview

The retained source is the public provider response with SHA-256 `9ac094eb5e26dfbe3957165cb31e8032dd3eb35ed05fa160297c8fbc07552792`. Run the following from the repository root against the parity registry. [Provider feed](https://tokenfactory.nebius.com/api/public/models_info) · [Retained bytes](evidence/model-registry-2026-12-03/models_info.json)

```sh
git show e7f5a53:internal/tofa/assets/model-registry.json > /tmp/tofa-parity-registry.json
python3 scripts/preview_model_registry.py docs/research/evidence/model-registry-2026-12-03/models_info.json --date 2026-12-03 --registry /tmp/tofa-parity-registry.json
```
