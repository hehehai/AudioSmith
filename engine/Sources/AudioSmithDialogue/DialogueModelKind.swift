import Foundation

/// Dedicated dialogue models that store custom weights beside a Qwen3 or
/// MOSS config and must not be routed through mlx-audio-swift's generic
/// TTS.loadModel().
public enum DialogueModelKind: Equatable, Sendable {
    case soulX
    case mossTTSD

    /// True when dir holds a SoulX-Podcast snapshot (s3gen.safetensors +
    /// soulxpodcast_config.json alongside a Qwen3 config.json).
    public static func isSoulX(_ dir: URL) -> Bool {
        let fm = FileManager.default
        return fm.fileExists(atPath: dir.appendingPathComponent("s3gen.safetensors").path)
            && fm.fileExists(atPath: dir.appendingPathComponent("soulxpodcast_config.json").path)
    }

    /// True when dir holds a MOSS-TTSD snapshot (codec.safetensors +
    /// config.json with model_type "moss_tts_delay" and n_vq == 16).
    public static func isMossTTSD(_ dir: URL) -> Bool {
        let fm = FileManager.default
        guard fm.fileExists(atPath: dir.appendingPathComponent("codec.safetensors").path),
              let data = try? Data(contentsOf: dir.appendingPathComponent("config.json")),
              let c = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else { return false }
        return c["model_type"] as? String == "moss_tts_delay" && c["n_vq"] as? Int == 16
    }

    /// Detects whether dir is a dedicated dialogue model folder.
    public static func detect(_ dir: URL) -> DialogueModelKind? {
        if isSoulX(dir) { return .soulX }
        if isMossTTSD(dir) { return .mossTTSD }
        return nil
    }
}
