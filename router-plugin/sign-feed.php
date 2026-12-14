<?php
/** opkg/usign envelope: "Ed" + 8-byte key id + Ed25519 key/signature. */
if(PHP_SAPI!=='cli'){http_response_code(404);exit;}
$root=dirname(__DIR__);$keyFile=$root.'/config/router-feed-key.php';
if(!is_file($keyFile)){
    $pair=sodium_crypto_sign_keypair();
    $key=['fingerprint'=>bin2hex(random_bytes(8)),'secret'=>base64_encode(sodium_crypto_sign_secretkey($pair))];
    $old=umask(0077);
    try{$handle=fopen($keyFile,'x');if(!$handle){throw new RuntimeException('Cannot create feed signing key');}fwrite($handle,"<?php\nreturn ".var_export($key,true).";\n");fclose($handle);chmod($keyFile,0600);}finally{umask($old);}
}
$key=require $keyFile;
$secret=base64_decode($key['secret'],true);$id=hex2bin($key['fingerprint']);
if(strlen($secret)!==SODIUM_CRYPTO_SIGN_SECRETKEYBYTES||strlen($id)!==8){throw new RuntimeException('Invalid feed signing key');}
$public=sodium_crypto_sign_publickey_from_secretkey($secret);
$message=stream_get_contents(STDIN);
$signature=sodium_crypto_sign_detached($message,$secret);
echo json_encode(['fingerprint'=>$key['fingerprint'],
    'public'=>'untrusted comment: KJRouter stable feed public key '.$key['fingerprint']."\n".base64_encode('Ed'.$id.$public)."\n",
    'signature'=>'untrusted comment: signed by key '.$key['fingerprint']."\n".base64_encode('Ed'.$id.$signature)."\n"]);
sodium_memzero($secret);
