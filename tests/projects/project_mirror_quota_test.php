<?php
if (PHP_SAPI !== 'cli') { http_response_code(404); exit; }
// Use a private in-memory database with actual SQL from the fast reservation path.
require dirname(__DIR__, 2) . '/app/modules/projects/services/MirrorUploadQuota.php';

final class ReservationFixture {
    use App\Services\MirrorUploadQuota;
    public $db;
    public $fullReads = 0;

    public function __construct() {
        $this->db = new class {
            public $pdo;
            public function __construct() {
                $this->pdo=new PDO('sqlite::memory:');
                $this->pdo->setAttribute(PDO::ATTR_ERRMODE,PDO::ERRMODE_EXCEPTION);
            }
            public function fetchOne($sql,$args) { $s=$this->pdo->prepare($sql);$s->execute($args);return $s->fetch(PDO::FETCH_ASSOC); }
            public function execute($sql,$args) { $s=$this->pdo->prepare($sql);$s->execute($args); }
        };
        $this->db->pdo->exec('CREATE TABLE pm_cloud_mirror_quota(license_id INT PRIMARY KEY,last_file_id INT,byte_ceiling INT); CREATE TABLE pm_cloud_files(id INTEGER PRIMARY KEY, license_id INT,size INT, live INT)');
    }
    private function access($license) { return ['upload'=>true,'quota'=>100,'notice'=>'']; }
    private function checkQuota($license,$size) {
        ++$this->fullReads;
        $row=$this->db->fetchOne('SELECT SUM(size) n FROM pm_cloud_files WHERE license_id=? AND live=1',[$license['id']]);
        if ((int)$row['n']+$size>100) {throw new RuntimeException('quota');}
    }
    public function check($lid,$size) { $this->checkMirrorReservation(['id'=>$lid],$size); }
}
$fx=new ReservationFixture;
$fx->db->pdo->exec('INSERT INTO pm_cloud_files VALUES(1,1,50,1),(2,2,200,1)');
$fx->check(1,45);
$fx->db->pdo->exec('INSERT INTO pm_cloud_files VALUES(3,1,45,1)');
$fx->check(1,5);
if ($fx->fullReads!==0) {throw new RuntimeException('unnecessary full accounting');}
try { $fx->check(1,6);throw new LogicException('quota exceeded silently'); } catch(RuntimeException $e) {if($e->getMessage()!=='quota'){throw $e;}}
$fx->db->pdo->exec('UPDATE pm_cloud_files SET live=0 WHERE id=1');
$fx->check(1,50);
if ($fx->fullReads!==2) {throw new RuntimeException('exact accounting not used at boundary');}
echo "project_mirror_quota_test OK\n";
