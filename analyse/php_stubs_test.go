package analyse

import "testing"

func TestProjectIndexLoadsBundledPHPStubs(t *testing.T) {
	idx := NewProjectIndex()
	if _, ok := idx.ResolveClass("UnitEnum"); !ok {
		t.Fatal("expected bundled UnitEnum from Core stubs")
	}
	if _, ok := idx.ResolveClass("BackedEnum"); !ok {
		t.Fatal("expected bundled BackedEnum from Core stubs")
	}
	if _, ok := idx.ResolveClass("ArrayObject"); !ok {
		t.Fatal("expected bundled ArrayObject from SPL stubs")
	}
	if _, ok := idx.ResolveClass("GdImage"); !ok {
		t.Fatal("expected bundled GdImage from GD stubs")
	}
	if _, ok := idx.ResolveMethod("DateTime", "createFromFormat"); !ok {
		t.Fatal("expected DateTime::createFromFormat")
	}
	if !idx.FunctionExists("ord") || !idx.FunctionExists("pack") || !idx.FunctionExists("chr") {
		t.Fatal("expected Standard library function stubs")
	}
	if !idx.FunctionExists("imagecreatetruecolor") {
		t.Fatal("expected GD extension function stubs")
	}
	if !idx.ConstantExists("PHP_INT_MAX") || !idx.ConstantExists("STR_PAD_LEFT") {
		t.Fatal("expected Standard library constant stubs")
	}
	if _, ok := idx.ResolveMethod("PHPUnit\\Framework\\Assert", "assertSame"); ok {
		t.Fatal("PHPUnit should come from indexed vendor, not bundled stubs")
	}
	traversable, ok := idx.ResolveClass("Traversable")
	if !ok || len(traversable.TemplateParams) != 2 {
		t.Fatalf("expected Traversable to be generic over TKey, TValue, got %#v, %v", traversable, ok)
	}
}

func TestPHPStubCatalogFollowsLanguageVersion(t *testing.T) {
	php82 := NewProjectIndexForVersion("8.2")
	if _, ok := php82.ResolveClass("Override"); ok {
		t.Fatal("PHP 8.2 must not expose Override")
	}
	php83 := NewProjectIndexForVersion("8.3")
	if _, ok := php83.ResolveClass("Override"); !ok {
		t.Fatal("expected Override in PHP 8.3 stubs")
	}
	if _, ok := php83.ResolveClass("Deprecated"); ok {
		t.Fatal("did not expect Deprecated before PHP 8.4")
	}
	php84 := NewProjectIndexForVersion("8.4")
	if _, ok := php84.ResolveClass("Deprecated"); !ok {
		t.Fatal("expected Deprecated in PHP 8.4 stubs")
	}
	php85 := NewProjectIndexForVersion("8.5")
	if _, ok := php85.ResolveClass("NoDiscard"); !ok {
		t.Fatal("expected NoDiscard in PHP 8.5 stubs")
	}
}

func TestProjectIndexLoadsBaselineExtensionFunctions(t *testing.T) {
	idx := NewProjectIndex()
	functions := []string{
		"checkdate", "date", "date_add", "date_create", "date_create_from_format",
		"date_create_immutable", "date_create_immutable_from_format", "date_date_set",
		"date_diff", "date_format", "date_get_last_errors", "date_interval_create_from_date_string",
		"date_interval_format", "date_isodate_set", "date_modify", "date_offset_get",
		"date_parse", "date_parse_from_format", "date_sub", "date_sun_info", "date_sunrise",
		"date_sunset", "date_time_set", "date_timestamp_get", "date_timestamp_set",
		"date_timezone_get", "date_timezone_set", "getdate", "gmmktime", "gmstrftime",
		"idate", "localtime", "mktime", "strftime", "strtotime", "timezone_abbreviations_list",
		"timezone_identifiers_list", "timezone_location_get", "timezone_name_from_abbr",
		"timezone_name_get", "timezone_offset_get", "timezone_open", "timezone_transitions_get",
		"timezone_version_get", "preg_filter", "preg_grep", "preg_replace_callback_array",
		"json_last_error", "json_last_error_msg", "getrandmax", "lcg_value", "mt_getrandmax",
		"rand", "srand", "token_get_all", "token_name",
	}
	for _, name := range functions {
		if !idx.FunctionExists(name) {
			t.Errorf("expected bundled baseline extension function %q", name)
		}
	}
}

func TestProjectIndexLoadsExtendedStandardGDCurlAndSimpleXMLStubs(t *testing.T) {
	idx := NewProjectIndex()
	for _, fn := range []string{
		"imagettftext", "imagettfbbox", "imageftbbox", "imagefilledpolygon", "imagecopymerge",
		"curl_init", "curl_setopt", "curl_exec", "curl_close",
		"simplexml_load_string", "simplexml_load_file",
		"property_exists", "spl_object_hash", "debug_backtrace", "filter_input",
		"iconv_strlen", "class_implements", "mime_content_type", "pcntl_signal", "dgettext",
	} {
		if !idx.FunctionExists(fn) {
			t.Errorf("expected bundled function stub %q", fn)
		}
	}
	for _, c := range []string{
		"ENT_NOQUOTES", "E_ALL", "JSON_HEX_TAG", "CURLOPT_URL", "CURLOPT_RETURNTRANSFER",
		"FILTER_VALIDATE_EMAIL", "PHP_URL_PATH", "SIGTERM", "IMAGETYPE_PNG",
	} {
		if !idx.ConstantExists(c) {
			t.Errorf("expected bundled constant stub %q", c)
		}
	}
	if _, ok := idx.ResolveClass("CurlHandle"); !ok {
		t.Error("expected bundled class stub CurlHandle")
	}
}

func TestProjectIndexLoadsMemcachedStubs(t *testing.T) {
	idx := NewProjectIndex()
	for _, cls := range []string{"Memcached", "MemcachedServer", "MemcachedException"} {
		if _, ok := idx.ResolveClass(cls); !ok {
			t.Errorf("expected bundled class stub %q", cls)
		}
	}
	for _, method := range []string{
		"__construct", "get", "getMulti", "set", "setMulti", "add", "replace",
		"delete", "deleteMulti", "cas", "increment", "decrement", "touch",
		"addServer", "addServers", "getResultCode", "getResultMessage",
		"setOption", "setOptions", "getOption", "flush", "quit", "checkKey",
	} {
		if _, ok := idx.ResolveMethod("Memcached", method); !ok {
			t.Errorf("expected bundled method Memcached::%s", method)
		}
	}
	if _, ok := idx.ResolveMethod("MemcachedServer", "run"); !ok {
		t.Error("expected bundled method MemcachedServer::run")
	}
	for _, constant := range []string{
		"OPT_COMPRESSION", "OPT_SERIALIZER", "OPT_BINARY_PROTOCOL",
		"RES_SUCCESS", "RES_NOTFOUND", "RES_STORED", "RES_DATA_EXISTS",
		"SERIALIZER_PHP", "SERIALIZER_IGBINARY", "GET_EXTENDED",
	} {
		if _, ok := idx.ResolveConstant("Memcached", constant); !ok {
			t.Errorf("expected bundled class constant Memcached::%s", constant)
		}
	}
}

func TestProjectIndexLoadsNewrelicStubs(t *testing.T) {
	idx := NewProjectIndex()
	for _, fn := range []string{
		"newrelic_add_custom_parameter",
		"newrelic_add_custom_span_parameter",
		"newrelic_add_custom_tracer",
		"newrelic_background_job",
		"newrelic_custom_metric",
		"newrelic_end_transaction",
		"newrelic_ignore_transaction",
		"newrelic_name_transaction",
		"newrelic_notice_error",
		"newrelic_record_custom_event",
		"newrelic_record_datastore_segment",
		"newrelic_set_appname",
		"newrelic_start_transaction",
		"newrelic_accept_distributed_trace_headers",
		"newrelic_insert_distributed_trace_headers",
		"newrelic_get_trace_metadata",
		"newrelic_is_sampled",
	} {
		if !idx.FunctionExists(fn) {
			t.Errorf("expected bundled function stub %q", fn)
		}
	}
	if _, ok := idx.ResolveClass("newrelic\\DistributedTracePayload"); !ok {
		t.Error("expected bundled class stub newrelic\\DistributedTracePayload")
	}
	for _, method := range []string{"text", "httpSafe"} {
		if _, ok := idx.ResolveMethod("newrelic\\DistributedTracePayload", method); !ok {
			t.Errorf("expected bundled method newrelic\\DistributedTracePayload::%s", method)
		}
	}
}

