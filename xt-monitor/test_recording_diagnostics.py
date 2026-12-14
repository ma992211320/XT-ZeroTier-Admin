from io import BytesIO
from unittest import TestCase
from unittest.mock import MagicMock, patch

from recording_diagnostics import probe_rtsp, summary


class RecordingDiagnosticsTests(TestCase):
    def test_probe_reports_tcp_timeout_before_rtsp(self):
        with patch("recording_diagnostics.socket.create_connection", side_effect=TimeoutError):
            result = probe_rtsp("192.168.45.125", 554)
        self.assertFalse(result["tcp"])
        self.assertIsNone(result["rtsp_status"])
        self.assertIn("默认路由", summary({"prefix": "0.0.0.0/0"}, result))
        self.assertIn("网关能回应", summary({"prefix": "192.168.45.0/24", "gateway_ping": "Success"}, result))

    def test_probe_records_only_the_unauthenticated_status(self):
        connection = MagicMock()
        connection.__enter__.return_value = connection
        connection.makefile.return_value = BytesIO(b"RTSP/1.0 401 Unauthorized\r\n")
        with patch("recording_diagnostics.socket.create_connection", return_value=connection):
            result = probe_rtsp("192.168.45.125", 2021)
        self.assertTrue(result["tcp"])
        self.assertEqual(result["rtsp_status"], 401)
        self.assertEqual(connection.sendall.call_args.args[0],
                         b"OPTIONS rtsp://192.168.45.125:2021/ RTSP/1.0\r\nCSeq: 1\r\n\r\n")
        self.assertIn("RTSP 服务有响应", summary({}, result))
