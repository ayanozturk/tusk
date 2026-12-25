<?php

const CURLOPT_URL = 0;
const CURLOPT_RETURNTRANSFER = 0;
const CURLOPT_HEADER = 0;
const CURLOPT_NOBODY = 0;
const CURLOPT_POST = 0;
const CURLOPT_POSTFIELDS = 0;
const CURLOPT_PUT = 0;
const CURLOPT_CUSTOMREQUEST = 0;
const CURLOPT_HTTPHEADER = 0;
const CURLOPT_HTTPGET = 0;
const CURLOPT_FOLLOWLOCATION = 0;
const CURLOPT_MAXREDIRS = 0;
const CURLOPT_TIMEOUT = 0;
const CURLOPT_TIMEOUT_MS = 0;
const CURLOPT_CONNECTTIMEOUT = 0;
const CURLOPT_CONNECTTIMEOUT_MS = 0;
const CURLOPT_SSL_VERIFYPEER = 0;
const CURLOPT_SSL_VERIFYHOST = 0;
const CURLOPT_CAINFO = 0;
const CURLOPT_CAPATH = 0;
const CURLOPT_SSLCERT = 0;
const CURLOPT_SSLKEY = 0;
const CURLOPT_SSLVERSION = 0;
const CURLOPT_USERAGENT = 0;
const CURLOPT_USERPWD = 0;
const CURLOPT_HTTPAUTH = 0;
const CURLOPT_COOKIE = 0;
const CURLOPT_COOKIEFILE = 0;
const CURLOPT_COOKIEJAR = 0;
const CURLOPT_REFERER = 0;
const CURLOPT_ENCODING = 0;
const CURLOPT_FAILONERROR = 0;
const CURLOPT_FILE = 0;
const CURLOPT_INFILE = 0;
const CURLOPT_INFILESIZE = 0;
const CURLOPT_WRITEFUNCTION = 0;
const CURLOPT_HEADERFUNCTION = 0;
const CURLOPT_READFUNCTION = 0;
const CURLOPT_PROGRESSFUNCTION = 0;
const CURLOPT_NOPROGRESS = 0;
const CURLOPT_PROXY = 0;
const CURLOPT_PROXYPORT = 0;
const CURLOPT_PROXYUSERPWD = 0;
const CURLOPT_PROXYTYPE = 0;
const CURLOPT_VERBOSE = 0;
const CURLOPT_STDERR = 0;
const CURLOPT_FRESH_CONNECT = 0;
const CURLOPT_FORBID_REUSE = 0;
const CURLOPT_AUTOREFERER = 0;
const CURLOPT_BINARYTRANSFER = 0;
const CURLOPT_BUFFERSIZE = 0;
const CURLOPT_HTTP_VERSION = 0;
const CURLOPT_IPRESOLVE = 0;
const CURLOPT_INTERFACE = 0;
const CURLOPT_PORT = 0;
const CURLOPT_RANGE = 0;
const CURLOPT_RESUME_FROM = 0;
const CURLOPT_SAFE_UPLOAD = 0;
const CURLOPT_UPLOAD = 0;
const CURLOPT_DNS_CACHE_TIMEOUT = 0;
const CURLOPT_PROTOCOLS = 0;
const CURLOPT_REDIR_PROTOCOLS = 0;
const CURLOPT_RESOLVE = 0;

const CURLINFO_HTTP_CODE = 0;
const CURLINFO_RESPONSE_CODE = 0;
const CURLINFO_EFFECTIVE_URL = 0;
const CURLINFO_CONTENT_TYPE = 0;
const CURLINFO_HEADER_SIZE = 0;
const CURLINFO_HEADER_OUT = 0;
const CURLINFO_REQUEST_SIZE = 0;
const CURLINFO_TOTAL_TIME = 0;
const CURLINFO_NAMELOOKUP_TIME = 0;
const CURLINFO_CONNECT_TIME = 0;
const CURLINFO_PRETRANSFER_TIME = 0;
const CURLINFO_STARTTRANSFER_TIME = 0;
const CURLINFO_REDIRECT_COUNT = 0;
const CURLINFO_REDIRECT_TIME = 0;
const CURLINFO_REDIRECT_URL = 0;
const CURLINFO_SIZE_UPLOAD = 0;
const CURLINFO_SIZE_DOWNLOAD = 0;
const CURLINFO_SPEED_DOWNLOAD = 0;
const CURLINFO_SPEED_UPLOAD = 0;
const CURLINFO_CONTENT_LENGTH_DOWNLOAD = 0;
const CURLINFO_CONTENT_LENGTH_UPLOAD = 0;
const CURLINFO_PRIMARY_IP = 0;

const CURLAUTH_BASIC = 0;
const CURLAUTH_DIGEST = 0;
const CURLAUTH_GSSNEGOTIATE = 0;
const CURLAUTH_NTLM = 0;
const CURLAUTH_ANY = 0;
const CURLAUTH_ANYSAFE = 0;

const CURL_HTTP_VERSION_NONE = 0;
const CURL_HTTP_VERSION_1_0 = 0;
const CURL_HTTP_VERSION_1_1 = 0;
const CURL_HTTP_VERSION_2_0 = 0;
const CURL_HTTP_VERSION_2TLS = 0;
const CURL_IPRESOLVE_WHATEVER = 0;
const CURL_IPRESOLVE_V4 = 0;
const CURL_IPRESOLVE_V6 = 0;
const CURL_SSLVERSION_DEFAULT = 0;
const CURL_SSLVERSION_TLSv1 = 0;
const CURL_SSLVERSION_TLSv1_0 = 0;
const CURL_SSLVERSION_TLSv1_1 = 0;
const CURL_SSLVERSION_TLSv1_2 = 0;
const CURL_SSLVERSION_TLSv1_3 = 0;
const CURLPROXY_HTTP = 0;
const CURLPROXY_SOCKS4 = 0;
const CURLPROXY_SOCKS5 = 0;

const CURLE_OK = 0;
const CURLE_OPERATION_TIMEDOUT = 0;
const CURLE_OPERATION_TIMEOUTED = 0;
const CURLE_COULDNT_CONNECT = 0;
const CURLE_COULDNT_RESOLVE_HOST = 0;
const CURLE_SSL_CONNECT_ERROR = 0;
const CURLE_GOT_NOTHING = 0;
const CURLM_OK = 0;
const CURLM_CALL_MULTI_PERFORM = 0;

final class CurlHandle {}
final class CurlMultiHandle {}
final class CurlShareHandle {}

class CURLFile
{
    public string $name = '';
    public string $mime = '';
    public string $postname = '';

    public function __construct(string $filename, ?string $mime_type = null, ?string $posted_filename = null) {}
    public function getFilename(): string { return ''; }
    public function getMimeType(): string { return ''; }
    public function getPostFilename(): string { return ''; }
    public function setMimeType(string $mime_type): void {}
    public function setPostFilename(string $posted_filename): void {}
}

function curl_init(?string $url = null): CurlHandle|false {}
function curl_setopt(CurlHandle $handle, int $option, mixed $value): bool {}
function curl_setopt_array(CurlHandle $handle, array $options): bool {}
function curl_exec(CurlHandle $handle): string|bool {}
function curl_close(CurlHandle $handle): void {}
function curl_errno(CurlHandle $handle): int {}
function curl_error(CurlHandle $handle): string {}
function curl_strerror(int $error_code): ?string {}
function curl_getinfo(CurlHandle $handle, ?int $option = null): mixed {}
function curl_reset(CurlHandle $handle): void {}
function curl_copy_handle(CurlHandle $handle): CurlHandle|false {}
function curl_escape(CurlHandle $handle, string $string): string|false {}
function curl_unescape(CurlHandle $handle, string $string): string|false {}
function curl_pause(CurlHandle $handle, int $flags): int {}
function curl_version(): array|false {}
function curl_multi_init(): CurlMultiHandle {}
function curl_multi_add_handle(CurlMultiHandle $multi_handle, CurlHandle $handle): int {}
function curl_multi_remove_handle(CurlMultiHandle $multi_handle, CurlHandle $handle): int {}
function curl_multi_exec(CurlMultiHandle $multi_handle, &$still_running): int {}
function curl_multi_select(CurlMultiHandle $multi_handle, float $timeout = 1.0): int {}
function curl_multi_getcontent(CurlHandle $handle): ?string {}
function curl_multi_info_read(CurlMultiHandle $multi_handle, &$queued_messages = null): array|false {}
function curl_multi_close(CurlMultiHandle $multi_handle): void {}
function curl_multi_errno(CurlMultiHandle $multi_handle): int {}
function curl_multi_strerror(int $error_code): ?string {}
function curl_multi_setopt(CurlMultiHandle $multi_handle, int $option, mixed $value): bool {}
function curl_share_init(): CurlShareHandle {}
function curl_share_setopt(CurlShareHandle $share_handle, int $option, mixed $value): bool {}
function curl_share_close(CurlShareHandle $share_handle): void {}
