import { baseDir } from "../../utils/file-security.js";
import { getPersonalityPromptDoc, savePersonalityPrompt } from "../../services/personality-prompt.ts";
import { registerAction } from "../router.ts";

registerAction("get_personality_prompt", () => getPersonalityPromptDoc(baseDir));
registerAction("set_personality_prompt", (params) => {
    savePersonalityPrompt(baseDir, params?.text);
    return getPersonalityPromptDoc(baseDir);
});
