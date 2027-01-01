"""Shared deterministic test configuration for the FastAPI test clients."""

import os

TEST_INTERNAL_TOKEN = "pytest-internal-token"
TEST_AUTH_HEADERS = {"X-Internal-Auth": TEST_INTERNAL_TOKEN}

os.environ["NLP_INTERNAL_TOKEN"] = TEST_INTERNAL_TOKEN
