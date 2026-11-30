# PDF Data Extractor Demo

This demo application allows you to extract structured data from PDF documents using JSON schemas and AI models.

## Features

- Upload and process PDF files
- Define custom JSON schemas for data extraction
- Pre-built schema examples (Invoice, Receipt, Form)
- View extracted data with token usage statistics
- Configurable temperature and model selection

## Prerequisites

Before running this demo, you need:

1. **Node.js** (version 18 or higher)
2. **llmman**, serving on `http://127.0.0.1:17434`
3. **A suitable AI model** for text extraction

## Setup Instructions

### 1. Install llmman and start the daemon

Install llmman as described in the [main README](../../README.md#installation). The daemon listens on `127.0.0.1:17434` by default and speaks the OpenAI API under `/v1`. `llmman pull` and `llmman run` start it when it is not running; to start it yourself:

```bash
llmman serve --detach
```

### 2. Pull a Suitable Model

You'll need a model capable of understanding and extracting text. Recommended models:

```bash
# Pull a general-purpose model
llmman pull gemma3
```

To search for models, run `llmman search <query>`, or visit [Docker Hub - AI Models](https://hub.docker.com/r/ai).

## Installation

1. **Navigate to the demo directory:**
   ```bash
   cd demos/extractor
   ```

2. **Install dependencies:**
   ```bash
   npm install
   ```

3. **Start the server:**
   ```bash
   npm start
   ```

   The server will start on `http://localhost:3000`

4. **Open the demo:**
   Open `demo.html` in your web browser (you can simply double-click the file or serve it with a local server)

## Usage Guide

### Basic Workflow

1. **Configure API Settings**
   - **Base API URL**: Set to `http://127.0.0.1:17434/v1` for llmman
   - **Model**: Select from available models

2. **Define Your Schema**
   - Use the provided examples (Invoice, Receipt, Form) or create your own
   - The schema defines what data to extract from the PDF
   - Use standard JSON Schema format with `type`, `properties`, etc.

3. **Upload a PDF**
   - Click "Choose File" and select your PDF document
   - Supported: Any text-based PDF (not scanned images without OCR)
   - You can use sample PDFs [invoice.pdf](invoice.pdf)

4. **Extract Data**
   - Click "Extract Data" button
   - Wait for processing (may take 10-30 seconds depending on PDF size and model)
   - View extracted data in the result section
