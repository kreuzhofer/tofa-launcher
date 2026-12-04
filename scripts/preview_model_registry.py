"""Preview reviewed metadata changes from a saved public Token Factory feed."""
import argparse
from datetime import date
import hashlib
import json
from pathlib import Path


SOURCE = "https://tokenfactory.nebius.com/api/public/models_info"
REGISTRY = Path(__file__).resolve().parents[1] / "internal/tofa/assets/model-registry.json"


def use_cases(record):
    values = record.get("use_cases", [])
    if not isinstance(values, list) or not all(isinstance(value, str) for value in values):
        raise ValueError("use_cases must contain a list of strings")
    return set(values)


def flavor_facts(flavor):
    uses = use_cases(flavor)
    context = flavor.get("max_model_len")
    name = flavor.get("model_name")
    input_types = {"text2text": ("text",), "image2text": ("text", "image")}
    output_types = {"text2text": ["text"], "image2text": ["text"], "embedding": ["embedding"]}
    modalities = [kind for kind in input_types.get(flavor.get("model_type"), ()) if kind in uses]
    return {
        "display_name": name if isinstance(name, str) and name.strip() else None,
        "context_window": context if type(context) is int and context > 0 else None,
        "input_modalities": modalities or None,
        "output_modalities": output_types.get(flavor.get("model_type")),
        "responses_api": True if "responses_api" in uses else None,
        "function_calling": True if "function_calling" in uses else None,
    }


def conflicting_facts(parent, flavor):
    problems = []
    status = parent.get("status")
    if status and status != "active":
        problems.append(f"Parent status is {status}")
    if flavor.get("deprecated") is True:
        problems.append("Provider marks this flavor deprecated")
    if parent.get("type") and flavor.get("model_type") and parent["type"] != flavor["model_type"]:
        problems.append("Parent and flavor disagree on model type")
    if flavor.get("model_type") == "text2text" and use_cases(flavor) & {"image", "video"}:
        problems.append("Text-only model type with visual use cases")
    if "use_cases" in parent and "use_cases" in flavor:
        different = use_cases(parent) ^ use_cases(flavor)
        for tag in sorted(different & {"text", "image", "video", "responses_api", "function_calling"}):
            problems.append(f"Parent and flavor disagree on {tag}")
    return problems


def preview(raw, registry, collected):
    models = registry["models"]
    if not isinstance(models, dict) or not all(isinstance(row, dict) for row in models.values()):
        raise ValueError("registry models must map exact IDs to metadata objects")
    proposed = {}
    provider = {}
    conflicts = {}
    unresolved = {}
    records = json.loads(raw)
    if not isinstance(records, list) or not records:
        raise ValueError("invalid or empty provider feed")
    for parent in records:
        if not isinstance(parent, dict) or not isinstance(parent.get("flavors"), list) or not parent["flavors"]:
            raise ValueError("provider record has no flavors")
        for flavor in parent["flavors"]:
            identity = flavor.get("model_id") if isinstance(flavor, dict) else None
            if not isinstance(identity, str) or not identity.strip() or identity != identity.strip():
                raise ValueError("invalid model_id in provider flavor")
            if identity in proposed:
                raise ValueError(f"duplicate exact model ID: {identity}")
            facts = flavor_facts(flavor)
            proposed[identity] = facts
            provider[identity] = {
                "status": parent.get("status"), "deprecated": flavor.get("deprecated"),
                "model_type": flavor.get("model_type"), "use_cases": sorted(use_cases(flavor)),
            }
            missing = sorted(key for key, value in {**facts, **provider[identity]}.items() if value is None)
            if missing:
                unresolved[identity] = missing
            problems = conflicting_facts(parent, flavor)
            if problems:
                conflicts[identity] = problems
    changes = {}
    for identity in proposed.keys() & models.keys():
        delta = {key: {"before": models[identity].get(key), "after": value}
                 for key, value in proposed[identity].items() if models[identity].get(key) != value}
        if delta:
            changes[identity] = delta
    return {
        "source": {"url": SOURCE, "date": collected.isoformat(), "sha256": hashlib.sha256(raw).hexdigest()},
        "additions": {identity: proposed[identity] for identity in proposed.keys() - models.keys()},
        "removals": sorted(models.keys() - proposed.keys()),
        "changes": changes,
        "provider": provider,
        "conflicts": conflicts,
        "unresolved": unresolved,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("feed", type=Path, help="saved JSON response from " + SOURCE)
    parser.add_argument("--date", required=True, type=date.fromisoformat, help="date the feed was retrieved")
    parser.add_argument("--registry", type=Path, default=REGISTRY)
    args = parser.parse_args()
    try:
        report = preview(args.feed.read_bytes(), json.loads(args.registry.read_bytes()), args.date)
    except (OSError, ValueError, KeyError, TypeError) as error:
        parser.exit(1, f"Could not preview model registry: {error}\n")
    print(json.dumps(report, indent=2, sort_keys=True))


if __name__ == "__main__":
    main()
