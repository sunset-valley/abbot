import { defineAgent, log } from "@livekit/agents";
import { TeamHubVoiceRuntimeClient } from "@linger/wire-contracts/teamhub-internal/client";

import {
  loadConfig,
  sonioxLanguageHints,
  sonioxRealtimeModel,
} from "./config.js";
import { SonioxASRProvider } from "./soniox.js";
import {
  VoiceTrackWorker,
  voicePurposeFromMetadata,
  voiceSpeechFromMetadata,
  voiceTrackFailureCode,
} from "./livekit-worker.js";
import type { ASRRecovery } from "./recovering-asr.js";

export default defineAgent({
  entry: async (ctx) => {
    const config = loadConfig();
    const purpose = voicePurposeFromMetadata(ctx.job.metadata);
    const dictation = purpose === "chat_dictation";
    const speech = voiceSpeechFromMetadata(ctx.job.metadata);
    // Recording always diarizes speakers; dictation has one speaker.
    const diarization = !dictation;
    const client = new TeamHubVoiceRuntimeClient(config.teamhubBaseUrl, () =>
      Promise.resolve(config.teamhubToken),
    );
    const onRecovery = ({ cause, replayMs, elapsedMs }: ASRRecovery) => {
      log().warn(
        {
          failureCode: voiceTrackFailureCode(cause),
          replayMs,
          elapsedMs,
          roomName: ctx.job.room?.name,
        },
        "Voice Runtime ASR replay submitted after reconnect",
      );
    };

    if (!config.sonioxApiKey)
      throw new Error("Voice transcription requires SONIOX_API_KEY");
    const languageHints =
      speech?.language && speech.language !== "auto"
        ? [speech.language]
        : sonioxLanguageHints;
    const asr = new SonioxASRProvider({
      apiKey: config.sonioxApiKey,
      model: sonioxRealtimeModel,
      languageHints,
      diarization,
      dictation,
      proxy: config.providerProxy,
      onRecovery,
    });
    // The SDK logs rejected shutdown callbacks but otherwise exits the job with 0.
    await new VoiceTrackWorker(client, asr, () => process.exit(1)).run(ctx);
  },
});
