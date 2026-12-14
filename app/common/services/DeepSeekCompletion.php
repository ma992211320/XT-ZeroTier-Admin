<?php
namespace App\Services;

/** Bounded transport shared by website diagnostics. No tools or streaming. */
final class DeepSeekCompletion
{
    public static function json(array $cfg, array $payload, ?callable $transport=null): array
    {
        if ($transport !== null) {
            $response = $transport($cfg,$payload);
        } else {
            $buffer = '';
            $ch = curl_init('https://api.deepseek.com/chat/completions');
            curl_setopt_array($ch, [
                CURLOPT_POST=>true, CURLOPT_POSTFIELDS=>json_encode($payload, JSON_THROW_ON_ERROR),
                CURLOPT_HTTPHEADER=>['Content-Type: application/json','Authorization: Bearer '.$cfg['api_key']],
                CURLOPT_CONNECTTIMEOUT=>5, CURLOPT_TIMEOUT=>18, CURLOPT_FOLLOWLOCATION=>false,
                CURLOPT_PROTOCOLS=>CURLPROTO_HTTPS, CURLOPT_SSL_VERIFYPEER=>true, CURLOPT_SSL_VERIFYHOST=>2,
                CURLOPT_WRITEFUNCTION=>static function($ch,$chunk) use (&$buffer) {
                    if (strlen($buffer)+strlen($chunk)>65536) { return 0; }
                    $buffer .= $chunk;
                    return strlen($chunk);
                },
            ]);
            try {
                if (curl_exec($ch) === false || curl_getinfo($ch,CURLINFO_RESPONSE_CODE) !== 200) {
                    throw new \RuntimeException('DeepSeek 暂不可用，请检查密钥、余额及网络');
                }
                $response = json_decode($buffer,true,64,JSON_THROW_ON_ERROR);
            } finally { curl_close($ch); }
        }
        if (($response['choices'][0]['finish_reason'] ?? '') !== 'stop') { throw new \RuntimeException('AI 分析未完整返回'); }
        $content = $response['choices'][0]['message']['content'] ?? null;
        if (!is_string($content) || trim($content)==='') { throw new \RuntimeException('AI 返回为空'); }
        $answer = json_decode($content,true,16,JSON_THROW_ON_ERROR);
        if (!is_array($answer)) { throw new \RuntimeException('AI 返回格式不正确'); }
        return $answer;
    }
}
