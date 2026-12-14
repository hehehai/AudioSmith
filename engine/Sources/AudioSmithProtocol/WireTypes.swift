import Foundation

// MARK: - Typed round trips (fixture tests, and the engine's request decoding)

/// The params type of a method, or nil when unknown.
public func paramsType(_ method: String) -> (Decodable & Encodable).Type? {
    switch method {
    case Method.hello: HelloParams.self
    case Method.stats, Method.flush, Method.shutdown, Method.modelsLoaded: Empty.self
    case Method.modelsLoad: LoadParams.self
    case Method.modelsUnload: UnloadParams.self
    case Method.ttsSynthesize: SynthesizeParams.self
    case Method.jobCancel: CancelParams.self
    case Method.jobProgress: ProgressParams.self
    case Method.ttsChunk: ChunkParams.self
    case Method.log: LogParams.self
    case Method.ttsEncodeVoice: EncodeVoiceParams.self
    case Method.sttTranscribe: TranscribeParams.self
    case Method.sttAlign: AlignParams.self
    case Method.vadDetect: VADParams.self
    case Method.enhanceRun: EnhanceParams.self
    case Method.mediaProbe: ProbeParams.self
    case Method.mediaDecode: DecodeParams.self
    case Method.mediaEncode: EncodeParams.self
    case Method.separateRun: SeparateParams.self
    case Method.diarizeRun: DiarizeParams.self
    case Method.mediaMux: MuxParams.self
    case Method.mediaThumbnail: ThumbnailParams.self
    case Method.mediaTranscode: TranscodeParams.self
    case Method.captureDevices: Empty.self
    case Method.captureStart: CaptureParams.self
    case Method.captureStop: CaptureStopParams.self
    case Method.captureLevel: LevelParams.self
    case Method.llmGenerate: LLMGenerateParams.self
    case Method.llmToken: LLMTokenParams.self
    case Method.watermarkEmbed: WatermarkEmbedParams.self
    case Method.watermarkDetect: WatermarkDetectParams.self
    case Method.ttsDialogue: DialogueParams.self
    case Method.ttsTurn: TurnParams.self
    case Method.engineMemory: MemoryParams.self
    case Method.engineConfig: EngineConfigParams.self
    default: nil
    }
}

/// The result type of a method, or nil when unknown.
public func resultType(_ method: String) -> (Decodable & Encodable).Type? {
    switch method {
    case Method.hello: HelloResult.self
    case Method.stats: StatsResult.self
    case Method.flush, Method.shutdown: Empty.self
    case Method.modelsLoad: LoadResult.self
    case Method.modelsUnload: UnloadResult.self
    case Method.modelsLoaded: LoadedResult.self
    case Method.ttsSynthesize: SynthesizeResult.self
    case Method.jobCancel: CancelResult.self
    case Method.ttsEncodeVoice: EncodeVoiceResult.self
    case Method.sttTranscribe: TranscribeResult.self
    case Method.sttAlign: AlignResult.self
    case Method.vadDetect: VADResult.self
    case Method.enhanceRun: EnhanceResult.self
    case Method.mediaProbe: ProbeResult.self
    case Method.mediaDecode: DecodeResult.self
    case Method.mediaEncode: EncodeResult.self
    case Method.separateRun: SeparateResult.self
    case Method.diarizeRun: DiarizeResult.self
    case Method.mediaMux: MuxResult.self
    case Method.mediaThumbnail: ThumbnailResult.self
    case Method.mediaTranscode: TranscodeResult.self
    case Method.llmGenerate: LLMGenerateResult.self
    case Method.watermarkEmbed: WatermarkEmbedResult.self
    case Method.watermarkDetect: WatermarkDetectResult.self
    case Method.captureDevices: DevicesResult.self
    case Method.captureStart: CaptureResult.self
    case Method.captureStop: CaptureStopResult.self
    case Method.ttsDialogue: DialogueResult.self
    case Method.engineConfig: EngineConfigResult.self
    default: nil
    }
}
