# Real-time Webcam Vision Model Demo

This demo allows you to interact with a vision model in real-time using your webcam. The model can analyze the video feed and answer questions about what it sees.

## Credits

This demo is based on the excellent work by [ngxson/smolvlm-realtime-webcam](https://github.com/ngxson/smolvlm-realtime-webcam). Thank you for creating this impressive demonstration!

## Prerequisites

Before running this demo, you need:

1. **llmman**, installed as described in the [main README](../../README.md#installation)
2. **The SmolVLM model** - Specifically `smolvlm:500M-Q8_0` (`docker.io/ai/smolvlm:500M-Q8_0`)

## Setup Instructions

1. **Pull the Model**

   ```bash
   llmman pull smolvlm:500M-Q8_0
   ```

   `llmman pull` starts the llmman daemon if it is not running. To start it yourself, run `llmman serve --detach`. The daemon listens on `127.0.0.1:17434`.

2. **Allow the page's origin (CORS)**

   Browser pages on `localhost`, `127.0.0.1`, `0.0.0.0` and `[::1]` are always allowed. A `demo.html` opened straight from the file system is not one of those origins, so start the daemon with `LLMMAN_ORIGINS` set to the origin the page is served from, or `*`:

   ```bash
   LLMMAN_ORIGINS='*' llmman serve --detach
   ```

   `LLMMAN_ORIGINS` applies when a new daemon starts; one that is already running keeps its settings until it is restarted. Serving `demo.html` from a local web server (for example `python3 -m http.server`) on `localhost` avoids the setting.

## Running the Demo

1. **Open the Demo**
   - Simply open `demo.html` in your web browser
   - You can open it directly from your file system or serve it with a local web server

2. **Grant Camera Permission**
   - Your browser will ask for camera access
   - Click "Allow" to grant permission

3. **Configure the Demo**
   - **Base API**: By default set to `http://127.0.0.1:17434`
     - Change it if you set `LLMMAN_HOST` to a different address
   - **Instruction**: Enter what you want the model to analyze (default: "What do you see?")
     - Examples: "Describe the scene", "What objects can you see?", "What is the person doing?"
   - **Interval**: Choose how often to send requests to the model (default: 500ms)
     - Shorter intervals = more responsive but higher resource usage
     - Longer intervals = lower resource usage but less real-time feel

4. **Start the Interaction**
   - Click the **Start** button
   - The model will begin analyzing your webcam feed
   - Responses will appear in the **Response** text area
   - Click **Stop** when you're done

## Learn More

- [llmman documentation](https://github.com/llmmanorg/llmman/tree/main/docs)
- [Original Demo by ngxson](https://github.com/ngxson/smolvlm-realtime-webcam)
- [SmolVLM Model Information](https://huggingface.co/HuggingFaceTB/SmolVLM-Instruct)
