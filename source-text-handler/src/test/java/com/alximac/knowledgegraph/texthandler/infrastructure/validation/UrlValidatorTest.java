package com.alximac.knowledgegraph.texthandler.infrastructure.validation;

import org.junit.jupiter.api.DisplayName;
import org.junit.jupiter.api.Test;
import static org.assertj.core.api.Assertions.*;

class UrlValidatorTest {

    @Test
    @DisplayName("Must accept valid http/https URLs")
    void mustAcceptValidUrls() {
        assertThatCode(() -> UrlValidator.validate("http://example.com")).doesNotThrowAnyException();
        assertThatCode(() -> UrlValidator.validate("https://example.com/path?query=1")).doesNotThrowAnyException();
    }

    @Test
    @DisplayName("Must reject invalid schemes")
    void mustRejectInvalidSchemes() {
        assertThatThrownBy(() -> UrlValidator.validate("ftp://example.com"))
            .isInstanceOf(UrlValidationException.class)
            .hasMessageContaining("Only http and https schemes are allowed");

        assertThatThrownBy(() -> UrlValidator.validate("file:///etc/passwd"))
            .isInstanceOf(UrlValidationException.class)
            .hasMessageContaining("Only http and https schemes are allowed");
    }

    @Test
    @DisplayName("Must reject localhost and 127.0.0.1")
    void mustRejectLocalhost() {
        assertThatThrownBy(() -> UrlValidator.validate("http://localhost/admin"))
            .isInstanceOf(UrlValidationException.class)
            .hasMessageContaining("Host cannot be localhost");

        assertThatThrownBy(() -> UrlValidator.validate("http://127.0.0.1/admin"))
            .isInstanceOf(UrlValidationException.class)
            .hasMessageContaining("Host cannot be localhost");
    }

    @Test
    @DisplayName("Must reject null or blank URL")
    void mustRejectNullUrl() {
        assertThatThrownBy(() -> UrlValidator.validate(null))
            .isInstanceOf(UrlValidationException.class)
            .hasMessageContaining("URL must not be null or empty");
    }
}
