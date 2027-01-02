package org.voltr.finance.widget.data

import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import java.io.IOException
import java.net.HttpURLConnection
import java.net.URI
import java.net.URL
import java.net.URLEncoder

class CashPositionApiException(
    val statusCode: Int?,
    override val message: String,
    cause: Throwable? = null,
) : Exception(message, cause)

class CashPositionApi(
    private val json: Json = defaultJson,
) {
    suspend fun fetchCashPosition(config: WidgetConfig): CashPositionResponse = withContext(Dispatchers.IO) {
        val userId = config.userId
            ?: throw CashPositionApiException(null, "User ID is required")
        val endpoint = buildPositionUrl(config.apiBaseUrl, userId, config.householdIds)
        val connection = (URL(endpoint).openConnection() as HttpURLConnection).apply {
            requestMethod = "GET"
            connectTimeout = 10_000
            readTimeout = 15_000
            setRequestProperty("Authorization", "Bearer ${config.apiKey.trim()}")
            setRequestProperty("Accept", "application/json")
        }
        try {
            val code = connection.responseCode
            val stream = if (code in 200..299) connection.inputStream else connection.errorStream
            val body = stream?.bufferedReader()?.use { it.readText() }.orEmpty()
            if (code !in 200..299) {
                val apiError = runCatching { json.decodeFromString<ApiErrorResponse>(body) }.getOrNull()
                val detail = apiError?.error?.message?.takeIf { it.isNotBlank() }
                    ?: when (code) {
                        401 -> "Invalid API key (401)"
                        403 -> "Access denied (403)"
                        404 -> "User or household not found (404)"
                        else -> "HTTP $code"
                    }
                throw CashPositionApiException(code, detail)
            }
            try {
                json.decodeFromString<CashPositionResponse>(body)
            } catch (e: Exception) {
                throw CashPositionApiException(code, "Unexpected response format", e)
            }
        } catch (e: CashPositionApiException) {
            throw e
        } catch (e: IOException) {
            throw CashPositionApiException(null, e.message ?: "Network unreachable", e)
        } finally {
            connection.disconnect()
        }
    }

    companion object {
        val defaultJson: Json = Json {
            ignoreUnknownKeys = true
            isLenient = true
            explicitNulls = false
        }

        fun buildPositionUrl(baseUrl: String, userId: Long, householdIds: List<Long>): String {
            val cleanBase = baseUrl.trim().trimEnd('/')
            val parsed = URI.create(cleanBase)
            require(parsed.scheme == "https" || parsed.scheme == "http") {
                "API URL must start with https:// or http://"
            }
            val params = buildList {
                add("userId=${URLEncoder.encode(userId.toString(), "UTF-8")}")
                householdIds.forEach { id ->
                    add("householdId=${URLEncoder.encode(id.toString(), "UTF-8")}")
                }
            }.joinToString("&")
            return "$cleanBase/v1/cash/position?$params"
        }
    }
}
